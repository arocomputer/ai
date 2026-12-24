use std::sync::Arc;

use serde::de::DeserializeOwned;
use tokio::time::timeout;

use crate::client::retry::{RetryPolicy, retry};
use crate::client::stream::ReplyStream;
use crate::error::{AnswerError, BoxError, Error};
use crate::protocols::anthropic::anthropic;
use crate::protocols::chat::chat;
use crate::protocols::responses::{ResponsesOptions, responses};
use crate::providers::endpoints::{destination, is_openai, needs_key};
use crate::transport::http::Transport;
use crate::transport::js::{self, Rejected};
use crate::turn::{
    Callback, Endpoint, Key, Limits, Outcome, Protocol, Provider, Reply, Request, Timeout, Turn,
};

/// How to reach a provider. Only the custom, llama.cpp, openai and anthropic
/// providers accept another `base_url`. Those and opencode-go accept another
/// `protocol`. Fill in what you need and spread `..Default::default()`.
#[derive(Clone, Debug, Default)]
pub struct Options {
    /// Leave it out only for anonymous access to your own server.
    pub key: Key,
    /// The API root. A custom provider needs one you trust.
    pub base_url: String,
    pub protocol: Option<Protocol>,
    /// Groups the tools under this name, which ChatGPT plans require.
    pub namespace: String,
    pub limits: Limits,
    /// Replaces the default HTTP client, for budgets or offline tests.
    pub transport: Option<Arc<dyn Transport>>,
    /// Your application's name and version, sent as the user agent.
    /// OpenCode Go requires it.
    pub app: String,
    /// Extra attempts after a transient failure. Zero disables retries.
    pub retries: u32,
    pub timeout: Timeout,
}

/// A stateless connection to one model. Pass the complete transcript on
/// every turn. Cloning is cheap, and clones can run turns at the same time.
#[derive(Clone)]
pub struct Client {
    inner: Arc<Inner>,
}

struct Inner {
    provider: String,
    #[cfg_attr(not(feature = "schema"), allow(dead_code))]
    protocol: Protocol,
    model: String,
    timeout: Timeout,
    runner: Arc<dyn Provider>,
}

/// Rejects a missing or malformed OpenCode Go credential before the user's
/// prompt is sent anywhere.
pub(crate) fn go_key(key: &str) -> Result<(), BoxError> {
    if js::blank(key) {
        return Err("missing OpenCode Go key".into());
    }
    if key.chars().any(|c| !('!'..='~').contains(&c)) {
        return Err("invalid OpenCode Go key".into());
    }
    Ok(())
}

/// Returns a client for one model, such as `"openai/gpt-5"`. Everything after
/// the first slash is the model ID. The provider is openai, chatgpt,
/// anthropic, google, openrouter, opencode-go, llama.cpp, ollama,
/// ollama-cloud, azure, amazon-bedrock or custom. Connecting sends nothing.
pub fn connect(id: &str, options: Options) -> Result<Client, Error> {
    let (provider, model) = id.split_once('/').unwrap_or((id, ""));
    if provider.is_empty() || js::blank(model) {
        return Err(Error::config(
            r#"name a provider and model, such as "openai/gpt-5""#,
        ));
    }
    if provider == "chatgpt" && js::blank(&options.namespace) {
        return Err(Error::config(
            "ChatGPT requires the public Responses endpoint and an application namespace",
        ));
    }
    let (root, protocol) = destination(provider, &options.base_url, options.protocol)?;
    if !options.namespace.is_empty() && protocol != Protocol::Responses {
        return Err(Error::config("only Responses accepts a namespace"));
    }
    options.timeout.check()?;
    let mut key = options.key;
    if provider == "opencode-go" {
        if js::blank(&options.app) {
            return Err(Error::config(
                "OpenCode Go requires your application's name in app",
            ));
        }
        match &key {
            Key::None => return Err(Error::config("missing OpenCode Go key")),
            Key::Fixed(fixed) => go_key(fixed).map_err(|error| Error::config(error.to_string()))?,
            Key::Supplied(_) => key = key.checked(go_key),
        }
    }
    if needs_key(provider, &root) {
        let missing =
            format!("set a key for {provider}, whose public endpoint rejects anonymous requests");
        match &key {
            Key::Fixed(fixed) if !js::blank(fixed) => {}
            Key::Supplied(_) => {
                key = key.checked(move |key| {
                    if js::blank(key) {
                        Err(missing.clone().into())
                    } else {
                        Ok(())
                    }
                })
            }
            _ => return Err(Error::config(missing)),
        }
    }
    let endpoint = Endpoint {
        base_url: root.clone(),
        key,
        app: options.app,
        timeout: Timeout {
            total: None,
            ..options.timeout
        },
        limits: options.limits,
        transport: options.transport,
    };
    let mut runner = match protocol {
        Protocol::Responses => responses(
            endpoint,
            ResponsesOptions {
                reasoning: is_openai(&root),
                namespace: options.namespace,
                isolate_named_tool: provider == "llama.cpp",
            },
        ),
        Protocol::Anthropic => anthropic(endpoint),
        Protocol::Chat => chat(endpoint),
    };
    if options.retries > 0 {
        runner = retry(
            runner,
            RetryPolicy {
                attempts: options.retries.saturating_add(1),
                ..RetryPolicy::default()
            },
        );
    }
    Ok(Client {
        inner: Arc::new(Inner {
            provider: provider.into(),
            protocol,
            model: model.into(),
            timeout: options.timeout,
            runner,
        }),
    })
}

type Check<T> = Box<dyn Fn(&str) -> Result<T, BoxError> + Send + Sync>;

/// The value [`Client::parse`] asks for: its JSON Schema and how to check the answer.
pub struct Json<T> {
    schema: serde_json::Value,
    prompt: bool,
    /// The schema came from the type, so a strict answer adapts it.
    #[cfg_attr(not(feature = "schema"), allow(dead_code))]
    pub(crate) derived: bool,
    parse: Check<T>,
}

impl<T: DeserializeOwned> Json<T> {
    /// Asks for this JSON Schema and decodes the answer into `T`. Add
    /// `#[serde(deny_unknown_fields)]` to reject fields the schema doesn't name.
    pub fn schema(schema: serde_json::Value) -> Json<T> {
        Json::with(schema, |answer| {
            serde_json::from_str(answer).map_err(Into::into)
        })
    }
}

impl<T> Json<T> {
    /// Asks for this JSON Schema and checks the answer's JSON text with
    /// `parse`, which must fail on an invalid value.
    pub fn with(
        schema: serde_json::Value,
        parse: impl Fn(&str) -> Result<T, BoxError> + Send + Sync + 'static,
    ) -> Json<T> {
        Json {
            schema,
            prompt: false,
            derived: false,
            parse: Box::new(parse),
        }
    }

    /// Asks for the schema in the instructions instead of requiring the
    /// provider's native schema support.
    pub fn prompt(mut self) -> Json<T> {
        self.prompt = true;
        self
    }
}

impl Client {
    /// Sends one turn and waits for the validated reply. It executes no
    /// tools. Use [`Client::stream`] to read text as it arrives.
    pub async fn generate(&self, turn: Turn) -> Result<Reply, Error> {
        self.run(turn, None).await
    }

    /// Sends one turn and yields text as it arrives, then the validated
    /// reply. Dropping the stream cancels the request.
    pub fn stream(&self, turn: Turn) -> ReplyStream {
        let client = self.clone();
        ReplyStream::new(move |on_text| {
            Box::pin(async move { client.run(turn, Some(on_text)).await })
        })
    }

    pub(crate) fn plan(&self) -> bool {
        self.inner.provider == "chatgpt"
    }

    pub(crate) async fn run(
        &self,
        turn: Turn,
        on_text: Option<Callback<str>>,
    ) -> Result<Reply, Error> {
        let inner = &self.inner;
        if inner.provider == "opencode-go" && js::blank(&turn.session) {
            return Err(Error::config(
                "OpenCode Go requires a stable session ID per conversation",
            ));
        }
        if self.plan() && turn.max_tokens.is_some() {
            return Err(Error::config(
                "ChatGPT plans set their own output limit, so leave out max_tokens",
            ));
        }
        let pending = inner.runner.generate(Request {
            model: inner.model.clone(),
            turn,
            on_text,
        });
        match inner.timeout.total {
            Some(limit) => timeout(limit, pending)
                .await
                .unwrap_or(Err(Error::Deadline)),
            None => pending.await,
        }
    }

    /// Sends one turn without tools and returns its JSON answer as `T`. It
    /// fails unless the turn completed as text holding one JSON document with
    /// no repeated keys. A rejected answer is an [`Error::Answer`] that keeps
    /// the reply. A native schema is never silently downgraded to a prompt.
    pub async fn parse<T>(&self, mut turn: Turn, want: Json<T>) -> Result<(T, Reply), Error> {
        if !want.schema.is_object() {
            return Err(Error::config("an answer needs a JSON Schema object"));
        }
        (turn.tools, turn.choice, turn.schema, turn.strict) = (Vec::new(), None, None, false);
        if want.prompt {
            turn.instructions
                .push_str(&format!("\nReturn only JSON matching {}", want.schema));
        } else {
            #[cfg(feature = "schema")]
            let schema = if want.derived {
                crate::schema::adapt(want.schema, self.inner.protocol == Protocol::Anthropic)
            } else {
                want.schema
            };
            #[cfg(not(feature = "schema"))]
            let schema = want.schema;
            (turn.schema, turn.strict) = (Some(schema), true);
        }
        let reply = self.generate(turn).await?;
        let rejected = |message: String, reply: Reply, source| {
            Error::Answer(Box::new(AnswerError {
                message,
                reply,
                source,
            }))
        };
        if reply.outcome != Outcome::Text {
            return Err(rejected(
                format!(
                    "expected a complete JSON answer, received {}",
                    reply.outcome
                ),
                reply,
                None,
            ));
        }
        match js::parse_unique(&reply.text) {
            Ok(_) => {}
            Err(Rejected::Duplicate) => {
                return Err(rejected(
                    "duplicate key in the JSON answer".into(),
                    reply,
                    None,
                ));
            }
            Err(Rejected::Invalid) => {
                return Err(rejected("invalid JSON answer".into(), reply, None));
            }
        }
        match (want.parse)(&reply.text) {
            Ok(value) => Ok((value, reply)),
            Err(source) => Err(rejected(source.to_string(), reply, Some(source))),
        }
    }
}

impl std::fmt::Debug for Client {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Client")
            .field("provider", &self.inner.provider)
            .field("model", &self.inner.model)
            .finish_non_exhaustive()
    }
}
