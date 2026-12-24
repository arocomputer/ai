use std::collections::{HashMap, HashSet};
use std::sync::Arc;

use crate::error::{Error, failed, interrupted, invalid};
use crate::protocols::result::{Draft, LooseCall, result};
use crate::transport::js::{self, Value, object};
use crate::transport::send::{Decoder, Exchange, send};
use crate::turn::{BoxFuture, Endpoint, Message, Protocol, Provider, Reply, Request, Tool};

/// Adjusts the Responses request for a server.
#[derive(Clone, Debug, Default)]
pub struct ResponsesOptions {
    /// Asks for encrypted reasoning, which stateless turns replay.
    pub reasoning: bool,
    /// Groups the tools under this name, which ChatGPT plans require.
    pub namespace: String,
    /// Offers only the named tool and requires a call, for servers that
    /// reject the standard function selector.
    pub isolate_named_tool: bool,
}

struct Responses {
    endpoint: Endpoint,
    options: ResponsesOptions,
}

/// Returns a client for the Responses protocol. Stateless turns replay
/// encrypted reasoning from the caller's transcript.
pub fn responses(endpoint: Endpoint, options: ResponsesOptions) -> Arc<dyn Provider> {
    Arc::new(Responses { endpoint, options })
}

pub(crate) fn bearer(key: &str) -> Vec<(&'static str, String)> {
    vec![("authorization", format!("Bearer {key}"))]
}

/// A caller's schema as the JSON text to send.
pub(crate) fn raw(schema: &serde_json::Value) -> Value {
    Value::Raw(schema.to_string())
}

/// Encodes a tool with its schema under the protocol's field name.
pub(crate) fn function(tool: &Tool, schema: &str) -> Value {
    let mut f =
        object! {"type" => "function", "name" => &tool.name, "description" => &tool.description};
    if !tool.schema.is_null() {
        js::set(&mut f, schema, raw(&tool.schema));
    }
    f
}

impl Provider for Responses {
    fn generate(&self, request: Request) -> BoxFuture<'_, Result<Reply, Error>> {
        Box::pin(async move {
            let turn = &request.turn;
            let namespace = &self.options.namespace;
            let mut input = Vec::new();
            for message in &turn.messages {
                match message {
                    Message::User { text } => input.push(object! {
                        "type" => "message", "role" => "user",
                        "content" => vec![object! {"type" => "input_text", "text" => text}],
                    }),
                    Message::Tool { id, output, .. } => {
                        input.push(object! {"type" => "function_call_output", "call_id" => id, "output" => output})
                    }
                    Message::Assistant { native: Some(native), .. } if native.protocol == Protocol::Responses => {
                        input.extend(native.items.iter().map(|item| Value::Raw(item.get().to_string())));
                    }
                    Message::Assistant { text, calls, .. } => {
                        if !text.is_empty() {
                            input.push(object! {
                                "type" => "message", "role" => "assistant",
                                "content" => vec![object! {"type" => "output_text", "text" => text}],
                            });
                        }
                        input.extend(calls.iter().map(|call| {
                            object! {"type" => "function_call", "call_id" => &call.id, "name" => &call.name, "arguments" => &call.arguments}
                        }));
                    }
                }
            }
            let mut body = object! {"model" => &request.model, "input" => input, "stream" => true, "store" => false};
            if let Some(limit) = turn.max_tokens {
                js::set(&mut body, "max_output_tokens", limit);
            }
            if !turn.instructions.is_empty() {
                js::set(&mut body, "instructions", &turn.instructions);
            }
            if self.options.reasoning {
                js::set(
                    &mut body,
                    "include",
                    vec![Value::from("reasoning.encrypted_content")],
                );
            }
            if !turn.effort.is_empty() {
                js::set(&mut body, "reasoning", object! {"effort" => &turn.effort});
            }
            if !turn.tools.is_empty() {
                let mut tools: Vec<&Tool> = turn.tools.iter().collect();
                match turn
                    .choice
                    .as_ref()
                    .map(|choice| (choice.name(), choice.mode()))
                {
                    Some((Some(name), _)) => {
                        js::set(&mut body, "parallel_tool_calls", false);
                        // llama.cpp parses named choices as Chat Completions objects even on /responses.
                        if !namespace.is_empty() || self.options.isolate_named_tool {
                            tools.retain(|tool| tool.name == name);
                            js::set(&mut body, "tool_choice", "required");
                        } else {
                            js::set(
                                &mut body,
                                "tool_choice",
                                object! {"type" => "function", "name" => name},
                            );
                        }
                    }
                    Some((None, mode)) => js::set(&mut body, "tool_choice", mode),
                    None => {}
                }
                let functions: Vec<Value> = tools
                    .iter()
                    .map(|tool| function(tool, "parameters"))
                    .collect();
                if namespace.is_empty() {
                    js::set(&mut body, "tools", functions);
                } else {
                    let group = object! {"type" => "namespace", "name" => namespace, "description" => "Application tools.", "tools" => functions};
                    js::set(&mut body, "tools", vec![group]);
                }
            }
            if let Some(schema) = &turn.schema {
                let mut format =
                    object! {"type" => "json_schema", "name" => "answer", "schema" => raw(schema)};
                if turn.strict {
                    js::set(&mut format, "strict", true);
                }
                js::set(&mut body, "text", object! {"format" => format});
            }
            send(
                &self.endpoint,
                "/responses",
                bearer,
                &request,
                body,
                Decoder::Responses {
                    namespace: namespace.clone(),
                },
            )
            .await
        })
    }
}

/// A decoded output item with the provider's text, which replay keeps.
struct Item {
    value: Value,
    raw: String,
}

fn check_status(item: &Value, partial: bool) -> Result<(), Error> {
    let status = item.at("status");
    if status.absent() || status.is("completed") {
        return Ok(());
    }
    if status.is("incomplete") {
        if !partial {
            return Err(invalid("incomplete response item"));
        }
    } else if item.at("type").is("message") || item.at("type").is("function_call") {
        return Err(invalid("unexpected item status"));
    }
    Ok(())
}

/// A tool call the stream announced before finishing it.
struct Announced {
    item: Value,
    /// Nothing until the stream sends any.
    args: Option<String>,
    done: bool,
}

pub(crate) async fn decode_responses(
    stream: &mut Exchange,
    namespace: &str,
) -> Result<Reply, Error> {
    let mut streamed: Vec<Item> = Vec::new();
    let mut pending: HashMap<u64, Announced> = HashMap::new();
    let mut finished: HashSet<u64> = HashSet::new();
    let (mut refusal, mut shown) = (false, false);
    loop {
        let Some(frame) = stream.next().await? else {
            return Err(interrupted());
        };
        let data = &frame.data;
        let kind = frame.kind();
        match kind {
            "response.output_text.delta" => {
                let Some(delta) = data.at("delta").str() else {
                    return Err(invalid("invalid response text delta"));
                };
                shown = shown || !delta.is_empty();
                stream.text(delta);
            }
            "response.refusal.delta" | "response.refusal.done" => refusal = true,
            "response.output_item.added" => {
                let call = data.at("item");
                if !call.at("type").is("function_call") {
                    continue;
                }
                let index = data
                    .at("output_index")
                    .index()
                    .filter(|i| !pending.contains_key(i) && !finished.contains(i));
                let Some(index) = index else {
                    return Err(invalid("invalid tool announcement"));
                };
                let mut entry = Announced {
                    item: call.clone(),
                    args: None,
                    done: false,
                };
                match call.at("arguments") {
                    Value::Undefined => {}
                    Value::String(s) => entry.args = (!s.is_empty()).then(|| s.clone()),
                    _ => return Err(invalid("invalid initial tool arguments")),
                }
                pending.insert(index, entry);
            }
            "response.function_call_arguments.delta" | "response.function_call_arguments.done" => {
                let call = data
                    .at("output_index")
                    .index()
                    .and_then(|index| pending.get_mut(&index))
                    .filter(|call| !call.done);
                let Some(call) = call else {
                    return Err(invalid("unexpected tool arguments"));
                };
                let (id, item_id) = (call.item.at("id"), data.at("item_id"));
                if id.truthy() && item_id.truthy() && !id.same(item_id) {
                    return Err(invalid("unexpected tool arguments"));
                }
                if kind == "response.function_call_arguments.delta" {
                    let Some(delta) = data.at("delta").str() else {
                        return Err(invalid("invalid tool delta"));
                    };
                    call.args.get_or_insert_default().push_str(delta);
                } else {
                    let arguments = data.at("arguments").str().filter(|arguments| {
                        call.args.as_deref().is_none_or(|sent| sent == *arguments)
                    });
                    let Some(arguments) = arguments else {
                        return Err(invalid("conflicting tool arguments"));
                    };
                    call.args.get_or_insert_with(|| arguments.to_string());
                    call.done = true;
                }
            }
            "response.output_item.done" => {
                let mut known = None;
                let index = data.at("output_index");
                if !index.undefined() {
                    let Some(index) = index.index().filter(|i| finished.insert(*i)) else {
                        return Err(invalid("invalid output index"));
                    };
                    known = Some(index);
                }
                let done = data.at("item");
                if let Some(call) = known.and_then(|index| pending.remove(&index)) {
                    let changed = call
                        .args
                        .as_ref()
                        .is_some_and(|args| !done.at("arguments").is(args));
                    let conflict = !done.at("type").is("function_call")
                        || changed
                        || ["id", "call_id", "name", "namespace"]
                            .iter()
                            .any(|key| !call.item.at(key).same(done.at(key)));
                    if conflict {
                        return Err(invalid("conflicting announced tool call"));
                    }
                }
                if done.at("type").str().is_none() {
                    return Err(invalid("invalid response item"));
                }
                if done.at("type").is("message") {
                    if let Some(parts) = done.at("content").array() {
                        refusal = refusal || parts.iter().any(|part| part.at("type").is("refusal"));
                    }
                }
                streamed.push(Item {
                    value: done.clone(),
                    raw: js::member(&frame.raw, "item").unwrap_or("null").to_string(),
                });
            }
            "response.completed" | "response.incomplete" => {
                let r = data.at("response");
                let status = r.at("status");
                if r.object().is_none()
                    || !(status.undefined() || status.is("completed") || status.is("incomplete"))
                {
                    return Err(invalid("unexpected response status"));
                }
                let output = r.at("output");
                let listed = output.array();
                if !output.undefined() && listed.is_none() {
                    return Err(invalid("invalid response output"));
                }
                let partial = kind == "response.incomplete" || status.is("incomplete");
                if !partial && !pending.is_empty() {
                    return Err(invalid("unfinished tool call"));
                }
                let reason = r.at("incomplete_details").at("reason");
                if !r.at("error").absent() || (!partial && !reason.absent()) {
                    return Err(invalid("conflicting response status"));
                }
                let settled: Vec<Item>;
                let last: &[Item] = match listed {
                    Some(output) => {
                        let texts = js::member(&frame.raw, "response")
                            .and_then(|r| js::member(r, "output"))
                            .and_then(js::elements);
                        let Some(texts) = texts.filter(|texts| texts.len() == output.len()) else {
                            return Err(invalid("invalid response output"));
                        };
                        settled = output
                            .iter()
                            .zip(texts)
                            .map(|(value, raw)| Item {
                                value: value.clone(),
                                raw: raw.to_string(),
                            })
                            .collect();
                        &settled
                    }
                    None => &streamed,
                };
                let mut kept: Vec<&Item> = Vec::new();
                let mut calls = Vec::new();
                let mut text = String::new();
                for item in last {
                    let value = &item.value;
                    let Some(kind) = value.at("type").str() else {
                        return Err(invalid("invalid response item"));
                    };
                    check_status(value, partial)?;
                    if kind == "reasoning" && !value.at("encrypted_content").truthy() {
                        continue;
                    }
                    kept.push(item);
                    match kind {
                        "function_call" => {
                            let Some(mut name) = value.at("name").str() else {
                                return Err(invalid("invalid tool name"));
                            };
                            let space = value.at("namespace");
                            if space.truthy() && !space.is(namespace) {
                                return Err(invalid("unexpected tool namespace"));
                            }
                            if !namespace.is_empty() {
                                let local = name
                                    .strip_prefix(namespace)
                                    .and_then(|rest| rest.strip_prefix(['.', ':', '/']));
                                name = local.unwrap_or(name);
                            }
                            calls.push(LooseCall {
                                id: value.at("call_id").clone(),
                                name: name.into(),
                                arguments: value.at("arguments").clone(),
                            });
                        }
                        "message" => {
                            // The item is replayed as it came, so another role would speak for the user or the app.
                            let role = value.at("role");
                            if !role.absent() && !role.is("assistant") {
                                return Err(invalid("unexpected message role"));
                            }
                            let Some(parts) = value.at("content").array() else {
                                return Err(invalid("invalid message"));
                            };
                            for part in parts {
                                if part.at("type").is("refusal") {
                                    refusal = true;
                                } else if part.at("type").is("output_text") {
                                    let Some(s) = part.at("text").str() else {
                                        return Err(invalid("invalid output text"));
                                    };
                                    text.push_str(s);
                                }
                            }
                        }
                        _ => {}
                    }
                }
                if listed.is_some() && !streamed.is_empty() {
                    for item in &streamed {
                        check_status(&item.value, partial)?;
                    }
                    let call = |item: &&Item| item.value.at("type").is("function_call");
                    let proposed: Vec<&Item> = streamed.iter().filter(call).collect();
                    let agreed: Vec<&Item> = kept.iter().copied().filter(call).collect();
                    let conflict = proposed.len() != agreed.len()
                        || proposed.iter().zip(&agreed).any(|(a, b)| {
                            ["call_id", "name", "namespace", "arguments"]
                                .iter()
                                .any(|key| !a.value.at(key).same(b.value.at(key)))
                        });
                    if conflict {
                        return Err(invalid("conflicting tool calls in final response"));
                    }
                }
                if shown && text.is_empty() && !partial {
                    return Err(invalid("completed response lost its streamed text"));
                }
                let incomplete = if refusal {
                    "refusal"
                } else if partial {
                    // A reason of another type is also the stop reason, which result rejects.
                    reason
                        .str()
                        .filter(|reason| !reason.is_empty())
                        .unwrap_or("incomplete")
                } else {
                    ""
                };
                let fallback = Value::from(if partial { "incomplete" } else { "completed" });
                let stop = [reason, status, &fallback]
                    .into_iter()
                    .find(|value| !value.absent())
                    .unwrap_or(&fallback);
                let usage = r.at("usage");
                return result(Draft {
                    text,
                    calls,
                    native: Some((
                        Protocol::Responses,
                        kept.iter().map(|item| item.raw.clone()).collect(),
                    )),
                    model: r.at("model").clone(),
                    stop: stop.clone(),
                    incomplete: incomplete.into(),
                    input: usage.at("input_tokens").clone(),
                    output: usage.at("output_tokens").clone(),
                    cached: usage.at("input_tokens_details").at("cached_tokens").clone(),
                    cache_write: Value::Undefined,
                });
            }
            "response.failed" => {
                let failure = data.at("response").at("error");
                return Err(stream_error(
                    failure.at("message"),
                    "the response failed",
                    failure.at("code"),
                ));
            }
            "error" => {
                let nested = data.at("error");
                let message = if data.at("message").truthy() {
                    data.at("message")
                } else {
                    nested.at("message")
                };
                let code = if data.at("code").absent() {
                    nested.at("code")
                } else {
                    data.at("code")
                };
                return Err(stream_error(
                    message,
                    "the provider reported an error",
                    code,
                ));
            }
            _ => {}
        }
    }
}

/// Reports a failure the provider sent inside an HTTP 200 stream.
pub(crate) fn stream_error(message: &Value, summary: &str, code: &Value) -> Error {
    let detail = if message.truthy() {
        message.text()
    } else {
        String::new()
    };
    let id = if code.absent() {
        String::new()
    } else {
        code.text()
    };
    failed(summary, 200, id, detail).into()
}
