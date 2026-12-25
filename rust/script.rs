//! Scripted replies, so an application can test its own code offline. The
//! script stands in for the HTTP transport, so Ai's encoding and validation
//! still run.

use std::sync::{Arc, Mutex};

use serde_json::{Value, json};

use crate::error::BoxError;
use crate::transport::http::{self, Response, Transport};
use crate::turn::{BoxFuture, Call, Outcome, Usage};

/// One scripted answer. A string is a complete text reply.
#[derive(Clone, Debug, Default)]
pub struct Reply {
    pub text: String,
    /// Calls may leave out `arguments`, which default to `{}`, and `id`,
    /// which defaults to call_1, call_2 and so on.
    pub calls: Vec<Call>,
    /// `None` for a reply that reports no usage. `cache_write` is ignored.
    pub usage: Option<Usage>,
    /// `Refused` or `Truncated` ends the reply early. Any other outcome is ignored.
    pub outcome: Option<Outcome>,
    /// Fails the request with this HTTP status instead. A client with
    /// retries tries again at once.
    pub status: Option<u16>,
}

impl From<&str> for Reply {
    fn from(text: &str) -> Self {
        Reply {
            text: text.into(),
            ..Reply::default()
        }
    }
}

/// What the client sent, without its credentials.
#[derive(Clone, Debug, PartialEq)]
pub struct Request {
    pub url: String,
    pub body: Value,
}

/// A transport that plays a script. Clones share the script, and concurrent
/// turns take replies in arrival order.
#[derive(Clone, Debug)]
pub struct Script {
    state: Arc<Mutex<State>>,
}

#[derive(Debug)]
struct State {
    replies: Vec<Reply>,
    requests: Vec<Request>,
    ids: u32,
}

/// Answers each request with the next reply, in the protocol the client
/// speaks. A request beyond the last reply fails with the code `script_ended`.
pub fn script<R: Into<Reply>>(replies: impl IntoIterator<Item = R>) -> Script {
    let replies = replies.into_iter().map(Into::into).collect();
    Script {
        state: Arc::new(Mutex::new(State {
            replies,
            requests: Vec::new(),
            ids: 0,
        })),
    }
}

impl Script {
    /// The value for `Options::transport`.
    pub fn transport(&self) -> Option<Arc<dyn Transport>> {
        Some(Arc::new(self.clone()))
    }

    /// What the client has sent so far.
    pub fn requests(&self) -> Vec<Request> {
        self.state
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
            .requests
            .clone()
    }

    fn answer(&self, request: http::Request) -> Result<Response, BoxError> {
        let mut state = self
            .state
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner());
        state.requests.push(Request {
            url: request.url.clone(),
            body: serde_json::from_slice(&request.body)?,
        });
        let Some(mut reply) = state.replies.get(state.requests.len() - 1).cloned() else {
            return Ok(failed(400, "script_ended"));
        };
        if let Some(status) = reply.status {
            return Ok(failed(status, "scripted"));
        }
        for call in &mut reply.calls {
            if call.id.is_empty() {
                state.ids += 1;
                call.id = format!("call_{}", state.ids);
            }
            if call.arguments.is_empty() {
                call.arguments = "{}".into();
            }
        }
        let events = match request.url.rsplit('/').next() {
            Some("responses") => responses(&reply),
            Some("messages") => messages(&reply),
            _ => chat(&reply),
        };
        let body: String = events
            .iter()
            .map(|event| format!("data: {event}\n\n"))
            .collect();
        Ok(Response::new(200, body).with_header("content-type", "text/event-stream"))
    }
}

impl Transport for Script {
    fn send(&self, request: http::Request) -> BoxFuture<'_, Result<Response, BoxError>> {
        Box::pin(async move { self.answer(request) })
    }
}

fn failed(status: u16, code: &str) -> Response {
    let body = json!({"error": {"type": code, "code": code, "message": "The test script returned this failure"}});
    Response::new(status, body.to_string())
        .with_header("content-type", "application/json")
        .with_header("retry-after", "0")
}

fn chat(reply: &Reply) -> Vec<Value> {
    let (mut delta, mut last) = (json!({}), json!({}));
    if !reply.text.is_empty() {
        delta["content"] = json!(reply.text);
    }
    let mut finish = "stop";
    if !reply.calls.is_empty() {
        finish = "tool_calls";
        let call = |(index, call): (usize, &Call)| json!({"index": index, "id": call.id, "type": "function", "function": {"name": call.name, "arguments": call.arguments}});
        delta["tool_calls"] = reply.calls.iter().enumerate().map(call).collect();
    }
    match reply.outcome {
        Some(Outcome::Refused) => last["refusal"] = json!("Refused"),
        Some(Outcome::Truncated) => finish = "length",
        _ => {}
    }
    let mut end = json!({"choices": [{"delta": last, "finish_reason": finish}]});
    if let Some(usage) = reply.usage {
        end["usage"] = json!({
            "prompt_tokens": usage.input, "completion_tokens": usage.output,
            "prompt_tokens_details": {"cached_tokens": usage.cached},
        });
    }
    vec![json!({"choices": [{"delta": delta}]}), end]
}

fn responses(reply: &Reply) -> Vec<Value> {
    let (mut events, mut content, mut output) = (Vec::new(), Vec::new(), Vec::new());
    if !reply.text.is_empty() {
        events.push(json!({"type": "response.output_text.delta", "delta": reply.text}));
        content.push(json!({"type": "output_text", "text": reply.text}));
    }
    if reply.outcome == Some(Outcome::Refused) {
        content.push(json!({"type": "refusal", "refusal": "Refused"}));
    }
    if !content.is_empty() {
        output.push(json!({"type": "message", "role": "assistant", "content": content}));
    }
    for call in &reply.calls {
        output.push(json!({"type": "function_call", "call_id": call.id, "name": call.name, "arguments": call.arguments}));
    }
    let (mut kind, mut done) = (
        "response.completed",
        json!({"status": "completed", "output": output}),
    );
    if reply.outcome == Some(Outcome::Truncated) {
        kind = "response.incomplete";
        done["status"] = json!("incomplete");
        done["incomplete_details"] = json!({"reason": "max_output_tokens"});
    }
    if let Some(usage) = reply.usage {
        done["usage"] = json!({
            "input_tokens": usage.input, "output_tokens": usage.output,
            "input_tokens_details": {"cached_tokens": usage.cached},
        });
    }
    events.push(json!({"type": kind, "response": done}));
    events
}

fn messages(reply: &Reply) -> Vec<Value> {
    let mut events = Vec::new();
    let mut blocks = 0;
    let mut add = |block: Value, delta: Value| {
        events
            .push(json!({"type": "content_block_start", "index": blocks, "content_block": block}));
        events.push(json!({"type": "content_block_delta", "index": blocks, "delta": delta}));
        events.push(json!({"type": "content_block_stop", "index": blocks}));
        blocks += 1;
    };
    if !reply.text.is_empty() {
        add(
            json!({"type": "text", "text": ""}),
            json!({"type": "text_delta", "text": reply.text}),
        );
    }
    for call in &reply.calls {
        add(
            json!({"type": "tool_use", "id": call.id, "name": call.name, "input": {}}),
            json!({"type": "input_json_delta", "partial_json": call.arguments}),
        );
    }
    let stop = match reply.outcome {
        Some(Outcome::Refused) => "refusal",
        Some(Outcome::Truncated) => "max_tokens",
        _ if !reply.calls.is_empty() => "tool_use",
        _ => "end_turn",
    };
    let mut end = json!({"type": "message_delta", "delta": {"stop_reason": stop}});
    if let Some(usage) = reply.usage {
        // Anthropic counts cached tokens apart from the rest of the input.
        end["usage"] = json!({
            "input_tokens": usage.input.saturating_sub(usage.cached), "output_tokens": usage.output,
            "cache_read_input_tokens": usage.cached,
        });
    }
    events.push(end);
    events.push(json!({"type": "message_stop"}));
    events
}
