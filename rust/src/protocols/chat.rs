use std::collections::{BTreeMap, HashMap};
use std::sync::Arc;

use crate::error::{Error, ProviderError, interrupted, invalid};
use crate::protocols::responses::{bearer, function, raw, stream_error};
use crate::protocols::result::{Draft, LooseCall, result};
use crate::providers::endpoints::GOOGLE_ROOT;
use crate::transport::js::{self, Value, object};
use crate::transport::send::{Decoder, Exchange, send};
use crate::turn::{BoxFuture, Endpoint, Message, Protocol, Provider, Reply, Request};

struct Chat {
    endpoint: Endpoint,
    google: bool,
}

/// Returns a client for Chat Completions, which delivers tool calls in
/// fragments keyed by index. On the Gemini endpoint it also replays thought
/// signatures with their calls.
pub fn chat(endpoint: Endpoint) -> Arc<dyn Provider> {
    let google = endpoint.base_url.trim_end_matches('/') == GOOGLE_ROOT;
    Arc::new(Chat { endpoint, google })
}

impl Provider for Chat {
    fn generate(&self, request: Request) -> BoxFuture<'_, Result<Reply, Error>> {
        Box::pin(async move {
            let turn = &request.turn;
            let mut messages = Vec::new();
            if !turn.instructions.is_empty() {
                messages.push(object! {"role" => "system", "content" => &turn.instructions});
            }
            for message in &turn.messages {
                match message {
                    Message::User { text } => {
                        messages.push(object! {"role" => "user", "content" => text})
                    }
                    Message::Tool { id, output, .. } => messages.push(
                        object! {"role" => "tool", "tool_call_id" => id, "content" => output},
                    ),
                    Message::Assistant {
                        text,
                        calls,
                        native,
                    } => {
                        let mut signatures = HashMap::new();
                        if let Some(native) = native
                            .as_ref()
                            .filter(|native| self.google && native.protocol == Protocol::Chat)
                        {
                            for item in &native.items {
                                let signed = js::parse(item.get()).unwrap_or(Value::Null);
                                if let (Some(id), Some(signature)) =
                                    (signed.at("id").str(), signed.at("signature").str())
                                {
                                    signatures.insert(id.to_string(), signature.to_string());
                                }
                            }
                        }
                        let mut message = object! {"role" => "assistant", "content" => Value::Null};
                        if !text.is_empty() {
                            js::set(&mut message, "content", text);
                        }
                        if !calls.is_empty() {
                            let calls: Vec<Value> = calls
                                .iter()
                                .map(|call| {
                                    let mut encoded = object! {
                                        "id" => &call.id, "type" => "function",
                                        "function" => object! {"name" => &call.name, "arguments" => &call.arguments},
                                    };
                                    if let Some(signature) = signatures.get(&call.id) {
                                        js::set(
                                            &mut encoded,
                                            "extra_content",
                                            object! {"google" => object! {"thought_signature" => signature}},
                                        );
                                    }
                                    encoded
                                })
                                .collect();
                            js::set(&mut message, "tool_calls", calls);
                        }
                        messages.push(message);
                    }
                }
            }
            let mut body = object! {
                "model" => &request.model, "messages" => messages, "stream" => true,
                "stream_options" => object! {"include_usage" => true},
            };
            if !turn.effort.is_empty() {
                js::set(&mut body, "reasoning_effort", &turn.effort);
            }
            if let Some(limit) = turn.max_tokens {
                js::set(&mut body, "max_tokens", limit);
            }
            if !turn.tools.is_empty() {
                let tools: Vec<Value> = turn
                    .tools
                    .iter()
                    .map(|tool| {
                        let mut f = function(tool, "parameters");
                        if let Value::Object(fields) = &mut f {
                            fields.remove("type");
                        }
                        object! {"type" => "function", "function" => f}
                    })
                    .collect();
                js::set(&mut body, "tools", tools);
                if let Some(choice) = &turn.choice {
                    match choice.name() {
                        Some(name) => {
                            js::set(
                                &mut body,
                                "tool_choice",
                                object! {"type" => "function", "function" => object! {"name" => name}},
                            );
                            js::set(&mut body, "parallel_tool_calls", false);
                        }
                        None => js::set(&mut body, "tool_choice", choice.mode()),
                    }
                }
            }
            if let Some(schema) = &turn.schema {
                let mut described = object! {"name" => "answer", "schema" => raw(schema)};
                if turn.strict {
                    js::set(&mut described, "strict", true);
                }
                js::set(
                    &mut body,
                    "response_format",
                    object! {"type" => "json_schema", "json_schema" => described},
                );
            }
            send(
                &self.endpoint,
                "/chat/completions",
                bearer,
                &request,
                body,
                Decoder::Chat {
                    google: self.google,
                },
            )
            .await
        })
    }
}

/// One tool call, assembled from the fragments that share its index.
struct Fragment {
    id: Value,
    name: String,
    arguments: String,
}

/// Keeps the first value that is neither missing nor null.
fn prefer(new: &Value, old: Value) -> Value {
    if new.absent() { old } else { new.clone() }
}

pub(crate) async fn decode_chat(stream: &mut Exchange, google: bool) -> Result<Reply, Error> {
    let mut parts: BTreeMap<u64, Fragment> = BTreeMap::new();
    let mut length = 0u64;
    let mut signatures: HashMap<u64, String> = HashMap::new();
    let mut signed = Vec::new();
    let mut text = String::new();
    let mut finish: Option<Value> = None;
    let (mut model, mut input, mut output, mut cached) = (
        Value::Undefined,
        Value::Undefined,
        Value::Undefined,
        Value::Undefined,
    );
    let mut refusal = false;
    while let Some(frame) = stream.next().await? {
        let data = &frame.data;
        let failure = data.at("error");
        if failure.truthy() {
            let code = if failure.at("code").absent() {
                failure.at("type")
            } else {
                failure.at("code")
            };
            return Err(stream_error(
                failure.at("message"),
                "the provider reported an error",
                code,
            ));
        }
        model = prefer(data.at("model"), model);
        let usage = data.at("usage");
        if usage.truthy() {
            input = prefer(usage.at("prompt_tokens"), input);
            output = prefer(usage.at("completion_tokens"), output);
            cached = prefer(
                usage.at("prompt_tokens_details").at("cached_tokens"),
                cached,
            );
        }
        // A string indexes like a list of characters, as in the TypeScript client.
        let choices = data.at("choices");
        let (count, choice) = match choices {
            Value::Array(list) => (list.len(), list.first().unwrap_or(&Value::Undefined)),
            Value::String(s) => (s.encode_utf16().count(), choices),
            _ => (0, &Value::Undefined),
        };
        if !choice.truthy() {
            continue;
        }
        let index = choice.at("index");
        if count != 1 || !(index.absent() || index.index() == Some(0)) {
            return Err(invalid("unexpected Chat choice"));
        }
        if finish.is_some() {
            return Err(invalid("choice after terminal event"));
        }
        let delta = choice.at("delta");
        refusal = refusal || delta.at("refusal").truthy();
        if delta.at("function_call").truthy() {
            return Err(invalid("legacy function call is unsupported"));
        }
        let content = delta.at("content");
        if !content.absent() {
            let Some(s) = content.str() else {
                return Err(invalid("invalid Chat text delta"));
            };
            text.push_str(s);
            stream.text(s);
        }
        let fragments = delta.at("tool_calls");
        if !fragments.absent() && fragments.array().is_none() {
            return Err(invalid("invalid tool fragments"));
        }
        for t in fragments.array().unwrap_or(&[]) {
            if !matches!(t, Value::Array(_) | Value::Object(_)) {
                return Err(invalid("invalid tool fragment"));
            }
            let index = t.at("index");
            let i = if index.absent() {
                Some(length)
            } else {
                index.index()
            };
            let Some(i) = i.filter(|i| *i <= 4095) else {
                return Err(ProviderError::new("invalid tool index", 200, "").into());
            };
            length = length.max(i + 1);
            let p = parts.entry(i).or_insert_with(|| Fragment {
                id: Value::from(""),
                name: String::new(),
                arguments: String::new(),
            });
            let signature = t.at("extra_content").at("google").at("thought_signature");
            if google && !signature.absent() {
                let previous = signatures.get(&i);
                let Some(s) = signature
                    .str()
                    .filter(|s| !s.is_empty() && previous.is_none_or(|p| p == s))
                else {
                    return Err(invalid("invalid tool signature"));
                };
                if previous.is_none() {
                    signed.push(i);
                }
                signatures.insert(i, s.to_string());
            }
            let kind = t.at("type");
            if kind.truthy() && !kind.is("function") {
                return Err(invalid("unsupported tool call type"));
            }
            let id = t.at("id");
            if id.truthy() {
                if p.id.truthy() && !id.same(&p.id) {
                    return Err(invalid("conflicting tool call IDs"));
                }
                p.id = id.clone();
            }
            let (name, arguments) = (
                t.at("function").at("name"),
                t.at("function").at("arguments"),
            );
            if (!name.absent() && name.str().is_none())
                || (!arguments.absent() && arguments.str().is_none())
            {
                return Err(invalid("invalid tool fragment"));
            }
            p.name.push_str(name.str().unwrap_or(""));
            p.arguments.push_str(arguments.str().unwrap_or(""));
        }
        let reason = choice.at("finish_reason");
        if reason.truthy() {
            finish = Some(reason.clone());
        }
    }
    let Some(finish) = finish else {
        return Err(interrupted());
    };
    let stop = finish.str().unwrap_or("");
    if !["stop", "tool_calls", "length", "content_filter"].contains(&stop) {
        return Err(invalid("unknown Chat finish reason"));
    }
    if parts.len() as u64 != length {
        return Err(invalid("missing tool index"));
    }
    if stop == "tool_calls" && parts.is_empty() {
        return Err(invalid("missing tool calls"));
    }
    if stop == "stop" && !parts.is_empty() && !refusal {
        return Err(invalid("tool calls with a text stop"));
    }
    let native = (!signed.is_empty()).then(|| {
        let items = signed
            .iter()
            .map(|i| object! {"id" => parts[i].id.clone(), "signature" => &signatures[i]}.encode());
        (Protocol::Chat, items.collect())
    });
    let incomplete = match stop {
        _ if refusal => "refusal",
        "length" => "max_output_tokens",
        "content_filter" => stop,
        _ => "",
    };
    let calls = parts
        .into_values()
        .map(|p| LooseCall {
            id: p.id,
            name: p.name.into(),
            arguments: p.arguments.into(),
        })
        .collect();
    result(Draft {
        text,
        calls,
        native,
        model,
        stop: stop.into(),
        incomplete: incomplete.into(),
        input,
        output,
        cached,
        cache_write: Value::Undefined,
    })
}
