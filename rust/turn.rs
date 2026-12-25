use std::any::Any;
use std::fmt;
use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;
use std::time::Duration;

use serde::{Deserialize, Deserializer, Serialize, Serializer};
use serde_json::value::RawValue;

use crate::error::{BoxError, Error, ProviderError};
use crate::transport::http::Transport;
use crate::transport::js;

/// A boxed future, as the traits in this crate return.
pub type BoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

/// A wire format. Replay native data only with its own protocol.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
#[non_exhaustive]
pub enum Protocol {
    Responses,
    Chat,
    Anthropic,
}

/// One transcript entry. It serializes in the format the TypeScript and Go
/// clients use, so a saved conversation moves between them.
#[derive(Clone, Debug, PartialEq)]
#[non_exhaustive]
pub enum Message {
    User {
        text: String,
    },
    Assistant {
        text: String,
        calls: Vec<Call>,
        /// What the provider needs to continue. Send it back unchanged.
        native: Option<Native>,
    },
    /// Answers the call with the same ID.
    Tool {
        id: String,
        name: String,
        output: String,
    },
}

/// A tool call the model proposed. `arguments` is the JSON text it produced,
/// unchanged. Validate it against the tool's contract before use.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct Call {
    pub id: String,
    pub name: String,
    pub arguments: String,
}

/// Signed or encrypted provider items for replay. Keep it with the assistant
/// message it arrived on and send it back unchanged.
#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct Native {
    pub protocol: Protocol,
    pub items: Vec<Box<RawValue>>,
}

impl PartialEq for Native {
    fn eq(&self, other: &Self) -> bool {
        self.protocol == other.protocol
            && self.items.len() == other.items.len()
            && self
                .items
                .iter()
                .zip(&other.items)
                .all(|(a, b)| a.get() == b.get())
    }
}

/// Returns a user message.
pub fn user(text: impl Into<String>) -> Message {
    Message::User { text: text.into() }
}

/// Returns the tool message that answers `call` with its output, or with a
/// description of why it failed.
pub fn answer(call: &Call, output: impl Into<String>) -> Message {
    Message::Tool {
        id: call.id.clone(),
        name: call.name.clone(),
        output: output.into(),
    }
}

#[derive(Serialize, Deserialize)]
struct WireMessage {
    role: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    text: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    calls: Option<Vec<Call>>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    native: Option<Native>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    id: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    name: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    output: Option<String>,
}

impl Serialize for Message {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        let mut wire = WireMessage {
            role: String::new(),
            text: None,
            calls: None,
            native: None,
            id: None,
            name: None,
            output: None,
        };
        match self.clone() {
            Message::User { text } => {
                wire.role = "user".into();
                wire.text = Some(text);
            }
            Message::Assistant {
                text,
                calls,
                native,
            } => {
                wire.role = "assistant".into();
                wire.text = Some(text);
                wire.calls = Some(calls);
                wire.native = native;
            }
            Message::Tool { id, name, output } => {
                wire.role = "tool".into();
                wire.id = Some(id);
                wire.name = Some(name);
                wire.output = Some(output);
            }
        }
        wire.serialize(serializer)
    }
}

impl<'de> Deserialize<'de> for Message {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let wire = WireMessage::deserialize(deserializer)?;
        Ok(match wire.role.as_str() {
            "user" => Message::User {
                text: wire.text.unwrap_or_default(),
            },
            "assistant" => Message::Assistant {
                text: wire.text.unwrap_or_default(),
                calls: wire.calls.unwrap_or_default(),
                native: wire.native,
            },
            "tool" => Message::Tool {
                id: wire.id.unwrap_or_default(),
                name: wire.name.unwrap_or_default(),
                output: wire.output.unwrap_or_default(),
            },
            _ => return Err(serde::de::Error::custom("invalid message role")),
        })
    }
}

/// Decodes a call's JSON object, or fails on invalid arguments.
pub(crate) type Parser = Arc<dyn Fn(&str) -> Result<Box<dyn Any + Send>, BoxError> + Send + Sync>;

/// A function the model may call. `schema` is a JSON Schema object. Build one
/// with [`tool`](crate::tool) to have [`decode`](crate::decode) check and type
/// its arguments.
#[derive(Clone, Default, Serialize, Deserialize)]
pub struct Tool {
    pub name: String,
    pub description: String,
    #[serde(default)]
    pub schema: serde_json::Value,
    #[serde(skip)]
    pub(crate) parse: Option<Parser>,
}

impl Tool {
    /// A tool whose arguments the application reads from `Call::arguments` itself.
    pub fn new(
        name: impl Into<String>,
        description: impl Into<String>,
        schema: serde_json::Value,
    ) -> Tool {
        Tool {
            name: name.into(),
            description: description.into(),
            schema,
            parse: None,
        }
    }
}

impl fmt::Debug for Tool {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("Tool")
            .field("name", &self.name)
            .field("description", &self.description)
            .field("schema", &self.schema)
            .field("typed", &self.parse.is_some())
            .finish()
    }
}

/// Constrains tool use for one turn. Leaving it out leaves the choice to the server.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Choice {
    Auto,
    Required,
    None,
    /// Requires exactly one call to the named tool.
    Named(String),
}

impl Choice {
    pub(crate) fn name(&self) -> Option<&str> {
        match self {
            Choice::Named(name) => Some(name),
            _ => None,
        }
    }

    pub(crate) fn mode(&self) -> &'static str {
        match self {
            Choice::Auto => "auto",
            Choice::Required => "required",
            Choice::None => "none",
            Choice::Named(_) => "named",
        }
    }
}

impl Serialize for Choice {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        match self {
            Choice::Named(name) => {
                use serde::ser::SerializeMap;
                let mut map = serializer.serialize_map(Some(1))?;
                map.serialize_entry("name", name)?;
                map.end()
            }
            other => serializer.serialize_str(other.mode()),
        }
    }
}

impl<'de> Deserialize<'de> for Choice {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        #[derive(Deserialize)]
        #[serde(untagged)]
        enum Wire {
            Mode(String),
            Named { name: String },
        }
        match Wire::deserialize(deserializer)? {
            Wire::Named { name } => Ok(Choice::Named(name)),
            Wire::Mode(mode) => match mode.as_str() {
                "auto" => Ok(Choice::Auto),
                "required" => Ok(Choice::Required),
                "none" => Ok(Choice::None),
                _ => Err(serde::de::Error::custom("invalid tool choice")),
            },
        }
    }
}

/// Token counts. `cached` is the part of `input` served from the provider's cache.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct Usage {
    pub input: u64,
    pub output: u64,
    pub cached: u64,
    /// Tokens written to the provider's cache, when it reported any.
    #[serde(
        default,
        rename = "cacheWrite",
        skip_serializing_if = "Option::is_none"
    )]
    pub cache_write: Option<u64>,
}

/// How a turn ended. Only `Text` and `Tools` are complete.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
#[non_exhaustive]
pub enum Outcome {
    Text,
    Tools,
    Refused,
    Paused,
    Truncated,
}

impl Outcome {
    pub fn as_str(self) -> &'static str {
        match self {
            Outcome::Text => "text",
            Outcome::Tools => "tools",
            Outcome::Refused => "refused",
            Outcome::Paused => "paused",
            Outcome::Truncated => "truncated",
        }
    }

    /// Whether the model finished its turn.
    pub fn complete(self) -> bool {
        matches!(self, Outcome::Text | Outcome::Tools)
    }
}

impl fmt::Display for Outcome {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Limits in bytes for one serialized request and the decoded response
/// bodies. A zero field uses the default: 8 MiB, 16 MiB, 2 MiB and 64 KiB.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Limits {
    pub request: usize,
    pub response: usize,
    pub event: usize,
    pub error: usize,
}

impl Limits {
    pub(crate) fn resolved(self) -> Limits {
        let or = |value: usize, default: usize| if value == 0 { default } else { value };
        Limits {
            request: or(self.request, 8 << 20),
            response: or(self.response, 16 << 20),
            event: or(self.event, 2 << 20),
            error: or(self.error, 64 << 10),
        }
    }
}

/// One `generate` call on a protocol client. Counts exclude HTTP headers. It
/// never carries credentials, prompts or response text.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Stats {
    /// Absent when the attempt fails before producing a valid response.
    pub outcome: Option<Outcome>,
    pub requests: u32,
    pub sent: u64,
    pub received: u64,
    /// Time for the whole turn.
    pub elapsed: Duration,
    /// Time until the first text.
    pub first_text: Option<Duration>,
    /// Reported output tokens per second, including connection time.
    pub speed: Option<f64>,
    pub request_id: Option<String>,
}

/// A failed attempt that will be retried after `wait`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct RetryEvent {
    /// Number of the failed attempt, starting at one.
    pub attempt: u32,
    pub wait: Duration,
    pub status: u16,
    pub code: String,
}

/// A function the client calls during a turn. It must not block.
pub struct Callback<T: ?Sized>(Arc<dyn Fn(&T) + Send + Sync>);

impl<T: ?Sized> Callback<T> {
    pub fn new(f: impl Fn(&T) + Send + Sync + 'static) -> Callback<T> {
        Callback(Arc::new(f))
    }

    pub(crate) fn call(&self, value: &T) {
        (self.0)(value)
    }
}

impl<T: ?Sized> Clone for Callback<T> {
    fn clone(&self) -> Self {
        Callback(self.0.clone())
    }
}

impl<T: ?Sized> fmt::Debug for Callback<T> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("Callback")
    }
}

/// The complete transcript and the tools offered for one request. Fill in
/// what you need and spread `..Default::default()` for the rest.
#[derive(Clone, Debug, Default)]
pub struct Turn {
    pub instructions: String,
    pub messages: Vec<Message>,
    pub tools: Vec<Tool>,
    pub choice: Option<Choice>,
    /// The provider's name for how hard to think, such as "low". Empty leaves it out.
    pub effort: String,
    /// Requests a JSON answer. Use `Client::parse` to validate it locally.
    pub schema: Option<serde_json::Value>,
    /// Requires native schema support for `schema`.
    pub strict: bool,
    /// Most tokens to generate, including thinking. ChatGPT plans set their own and reject this.
    pub max_tokens: Option<u32>,
    /// A stable id for the conversation, which gateways use to route and cache.
    pub session: String,
    pub on_retry: Option<Callback<RetryEvent>>,
    pub on_stats: Option<Callback<Stats>>,
}

impl Turn {
    /// A turn with these messages and nothing else set.
    pub fn new(messages: impl Into<Vec<Message>>) -> Turn {
        Turn {
            messages: messages.into(),
            ..Turn::default()
        }
    }
}

/// A turn bound to a model, as a [`Provider`] receives it.
#[derive(Clone, Debug, Default)]
pub struct Request {
    pub model: String,
    pub turn: Turn,
    /// Receives provisional text. Only the returned reply has tool calls.
    pub on_text: Option<Callback<str>>,
}

/// One validated turn. Only the outcomes `Text` and `Tools` are complete.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Reply {
    pub text: String,
    /// Empty unless the outcome is `Tools`.
    pub calls: Vec<Call>,
    /// Append this to the conversation. It carries what the provider needs to continue.
    pub message: Message,
    pub outcome: Outcome,
    /// The provider's own reason for stopping.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub stop: Option<String>,
    /// `None` when the provider reported no token counts, which is different
    /// from reporting zero.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub usage: Option<Usage>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub model: Option<String>,
    #[serde(default, rename = "requestId", skip_serializing_if = "Option::is_none")]
    pub request_id: Option<String>,
}

/// Bounds a turn's phases. `None` sets no limit.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Timeout {
    /// Covers the whole turn, including key lookup and retries.
    pub total: Option<Duration>,
    /// Covers the wait for each response to start.
    pub first_byte: Option<Duration>,
    /// Covers each gap between received data.
    pub idle: Option<Duration>,
}

impl Timeout {
    /// A limit on the whole turn and nothing else.
    pub fn total(limit: Duration) -> Timeout {
        Timeout {
            total: Some(limit),
            ..Timeout::default()
        }
    }

    pub(crate) fn check(&self) -> Result<(), Error> {
        if [self.total, self.first_byte, self.idle].contains(&Some(Duration::ZERO)) {
            return Err(Error::config("timeouts must be longer than zero"));
        }
        Ok(())
    }
}

/// Generates one model turn. Implementations retry nothing; see [`retry`](crate::retry).
pub trait Provider: Send + Sync {
    fn generate(&self, request: Request) -> BoxFuture<'_, Result<Reply, Error>>;
}

type Supplier = Arc<dyn Fn(bool) -> BoxFuture<'static, Result<String, BoxError>> + Send + Sync>;

/// A credential. `Debug` never prints it.
#[derive(Clone, Default)]
pub enum Key {
    /// Anonymous access, for your own server only.
    #[default]
    None,
    Fixed(String),
    /// See [`Key::supply`].
    Supplied(Supplier),
}

impl Key {
    /// A key looked up for every request. The function receives `true` once,
    /// after the provider rejects the previous token with HTTP 401.
    pub fn supply<F, Fut>(supplier: F) -> Key
    where
        F: Fn(bool) -> Fut + Send + Sync + 'static,
        Fut: Future<Output = Result<String, BoxError>> + Send + 'static,
    {
        Key::Supplied(Arc::new(move |renew| Box::pin(supplier(renew))))
    }

    pub(crate) fn anonymous(&self) -> bool {
        match self {
            Key::None => true,
            Key::Fixed(key) => key.is_empty(),
            Key::Supplied(_) => false,
        }
    }

    /// Checks every key with `check` before it is used.
    pub(crate) fn checked(
        self,
        check: impl Fn(&str) -> Result<(), BoxError> + Send + Sync + 'static,
    ) -> Key {
        match self {
            Key::Supplied(supplier) => {
                let check = Arc::new(check);
                Key::Supplied(Arc::new(move |renew| {
                    let (pending, check) = (supplier(renew), check.clone());
                    Box::pin(async move {
                        let key = pending.await?;
                        check(&key)?;
                        Ok(key)
                    })
                }))
            }
            other => other,
        }
    }
}

impl fmt::Debug for Key {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(match self {
            Key::None => "Key::None",
            Key::Fixed(_) => "Key::Fixed(<private>)",
            Key::Supplied(_) => "Key::Supplied",
        })
    }
}

impl From<&str> for Key {
    fn from(key: &str) -> Self {
        Key::Fixed(key.into())
    }
}

impl From<String> for Key {
    fn from(key: String) -> Self {
        Key::Fixed(key)
    }
}

/// A trusted API root and how to reach it.
#[derive(Clone, Debug, Default)]
pub struct Endpoint {
    /// API root, such as `https://api.openai.com/v1`.
    pub base_url: String,
    pub key: Key,
    /// Your application's name and version, sent as the user agent.
    pub app: String,
    pub timeout: Timeout,
    pub limits: Limits,
    /// Replaces the default HTTP client, for budgets or offline tests.
    pub transport: Option<Arc<dyn Transport>>,
}

/// Checks a reply against the requested tool choice.
pub(crate) type Policy = Box<dyn Fn(&Reply) -> Result<(), Error> + Send + Sync>;

/// Validates the requested choice before any key lookup and returns the check
/// to run on the reply, or nothing when no choice was made.
pub(crate) fn tool_policy(turn: &Turn) -> Result<Option<Policy>, Error> {
    let Some(choice) = turn.choice.clone() else {
        return Ok(None);
    };
    let offered: std::collections::HashSet<String> =
        turn.tools.iter().map(|tool| tool.name.clone()).collect();
    if offered.len() != turn.tools.len() {
        return Err(Error::config("duplicate tool name"));
    }
    if choice == Choice::Required && offered.is_empty() {
        return Err(Error::config("required tool choice needs tools"));
    }
    if let Some(name) = choice.name() {
        if js::blank(name) || !offered.contains(name) {
            return Err(Error::config("invalid tool choice or unknown tool"));
        }
    }
    Ok(Some(Box::new(move |reply| {
        if !reply.outcome.complete() {
            return Ok(());
        }
        let calls = &reply.calls;
        let ignored = match &choice {
            Choice::Required => calls.is_empty(),
            Choice::None => !calls.is_empty(),
            Choice::Named(name) => calls.len() != 1 || &calls[0].name != name,
            Choice::Auto => false,
        };
        if ignored || calls.iter().any(|call| !offered.contains(&call.name)) {
            return Err(
                ProviderError::new("provider ignored tool choice", 200, "invalid_turn").into(),
            );
        }
        Ok(())
    })))
}
