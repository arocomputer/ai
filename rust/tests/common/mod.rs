//! Shared by the integration tests: the portable fixtures and offline transports.
#![allow(dead_code)]

use std::future::Future;
use std::path::Path;
use std::sync::Arc;

use ai::http::{Request, Response, Transport};
use ai::{BoxError, Client, Options, Protocol, Turn};
use serde_json::Value;

/// Reads ../fixtures/name.json at the repository root.
pub fn load(name: &str) -> Value {
    let path = Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../fixtures")
        .join(format!("{name}.json"));
    serde_json::from_str(&std::fs::read_to_string(path).unwrap()).unwrap()
}

pub fn transport<F, Fut>(f: F) -> Option<Arc<dyn Transport>>
where
    F: Fn(Request) -> Fut + Send + Sync + 'static,
    Fut: Future<Output = Result<Response, BoxError>> + Send + 'static,
{
    Some(Arc::new(f))
}

/// Frames events the way the fixtures ask: `data: ` and two CRLF sequences.
pub fn wire(events: &[Value]) -> String {
    events
        .iter()
        .map(|event| format!("data: {event}\r\n\r\n"))
        .collect()
}

/// A response whose body arrives one byte at a time.
pub fn reply(status: u16, body: impl AsRef<[u8]>) -> Response {
    Response::chunks(status, body.as_ref().iter().map(|byte| vec![*byte]))
}

pub fn protocol(name: &Value) -> Protocol {
    serde_json::from_value(name.clone()).unwrap()
}

/// Connects to a custom endpoint whose transport is the given function.
pub fn scripted<F, Fut>(protocol: Protocol, f: F) -> Client
where
    F: Fn(Request) -> Fut + Send + Sync + 'static,
    Fut: Future<Output = Result<Response, BoxError>> + Send + 'static,
{
    let options = Options {
        base_url: "https://example.invalid/v1".into(),
        protocol: Some(protocol),
        transport: transport(f),
        ..Default::default()
    };
    ai::connect("custom/fixture", options).unwrap()
}

/// Reads a turn written the way the TypeScript client takes it.
pub fn turn(json: &Value) -> Turn {
    let field = |name: &str| json.get(name).cloned();
    let text = |name: &str| {
        field(name)
            .and_then(|v| v.as_str().map(str::to_string))
            .unwrap_or_default()
    };
    Turn {
        instructions: text("instructions"),
        messages: field("messages")
            .map(|v| serde_json::from_value(v).unwrap())
            .unwrap_or_default(),
        tools: field("tools")
            .map(|v| serde_json::from_value(v).unwrap())
            .unwrap_or_default(),
        choice: field("choice").map(|v| serde_json::from_value(v).unwrap()),
        effort: text("effort"),
        schema: field("schema"),
        strict: field("strict").is_some_and(|v| v == true),
        max_tokens: field("maxTokens").map(|v| v.as_u64().unwrap() as u32),
        session: text("session"),
        ..Default::default()
    }
}

pub fn body(request: &Request) -> Value {
    serde_json::from_slice(&request.body).unwrap()
}

/// The path of a request's URL.
pub fn path(request: &Request) -> &str {
    let rest = request.url.split_once("://").unwrap().1;
    &rest[rest.find('/').unwrap()..]
}
/// A body that delivers a prefix and then stalls until it is dropped, which
/// sets the flag.
pub struct Stalled {
    pub prefix: Option<Vec<u8>>,
    pub dropped: Arc<std::sync::atomic::AtomicBool>,
}

impl futures_core::Stream for Stalled {
    type Item = Result<Vec<u8>, BoxError>;
    fn poll_next(
        mut self: std::pin::Pin<&mut Self>,
        _: &mut std::task::Context<'_>,
    ) -> std::task::Poll<Option<Self::Item>> {
        match self.prefix.take().filter(|prefix| !prefix.is_empty()) {
            Some(prefix) => std::task::Poll::Ready(Some(Ok(prefix))),
            None => std::task::Poll::Pending,
        }
    }
}

impl Drop for Stalled {
    fn drop(&mut self) {
        self.dropped
            .store(true, std::sync::atomic::Ordering::SeqCst);
    }
}

pub fn stalled(prefix: &str, dropped: &Arc<std::sync::atomic::AtomicBool>) -> Response {
    let body = Stalled {
        prefix: Some(prefix.as_bytes().to_vec()),
        dropped: dropped.clone(),
    };
    Response {
        status: 200,
        headers: Vec::new(),
        body: Box::pin(body),
    }
}

/// A body that fails after delivering its data.
pub fn broken(status: u16, data: &str) -> Response {
    struct Broken(Vec<Result<Vec<u8>, BoxError>>);
    impl futures_core::Stream for Broken {
        type Item = Result<Vec<u8>, BoxError>;
        fn poll_next(
            mut self: std::pin::Pin<&mut Self>,
            _: &mut std::task::Context<'_>,
        ) -> std::task::Poll<Option<Self::Item>> {
            std::task::Poll::Ready(self.0.pop())
        }
    }
    let body = Broken(vec![
        Err("connection reset".into()),
        Ok(data.as_bytes().to_vec()),
    ]);
    Response {
        status,
        headers: Vec::new(),
        body: Box::pin(body),
    }
}

pub const COMPLETED: &str = "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":0,\"output_tokens\":0}}}\n\n";

pub fn hello() -> Turn {
    Turn {
        messages: vec![ai::user("Hello")],
        ..Default::default()
    }
}

/// Connects to a custom Responses endpoint with these options and transport.
pub fn connect<F, Fut>(options: Options, f: F) -> Client
where
    F: Fn(Request) -> Fut + Send + Sync + 'static,
    Fut: Future<Output = Result<Response, BoxError>> + Send + 'static,
{
    let options = Options {
        protocol: Some(Protocol::Responses),
        base_url: if options.base_url.is_empty() {
            "https://example.invalid/v1".into()
        } else {
            options.base_url
        },
        transport: transport(f),
        ..options
    };
    ai::connect("custom/fixture", options).unwrap()
}

pub fn text_delta(text: &str) -> String {
    format!(
        "data: {}\n\n",
        serde_json::json!({"type": "response.output_text.delta", "delta": text})
    )
}

pub fn chat_answer(content: &str, finish: &str) -> Response {
    let chunk =
        serde_json::json!({"choices": [{"delta": {"content": content}, "finish_reason": finish}]});
    reply(200, format!("data: {chunk}\n\n"))
}
