use std::collections::{BTreeMap, HashSet};
use std::sync::Arc;

use crate::error::{Error, ProviderError, interrupted, invalid};
use crate::protocols::responses::{function, raw, stream_error};
use crate::protocols::result::{Draft, LooseCall, result};
use crate::transport::js::{self, Object, Value, object};
use crate::transport::send::{Decoder, Exchange, send};
use crate::turn::{BoxFuture, Endpoint, Message, Protocol, Provider, Reply, Request};

struct Anthropic {
    endpoint: Endpoint,
}

/// Returns a client for Anthropic Messages. It replays signed thinking blocks
/// and groups tool results into user turns.
pub fn anthropic(endpoint: Endpoint) -> Arc<dyn Provider> {
    Arc::new(Anthropic { endpoint })
}

fn auth(key: &str) -> Vec<(&'static str, String)> {
    vec![
        ("x-api-key", key.to_string()),
        ("anthropic-version", "2023-06-01".to_string()),
    ]
}

impl Provider for Anthropic {
    fn generate(&self, request: Request) -> BoxFuture<'_, Result<Reply, Error>> {
        Box::pin(async move {
            let turn = &request.turn;
            let mut system = turn.instructions.clone();
            if let Some(schema) = turn.schema.as_ref().filter(|_| !turn.strict) {
                system.push_str(&format!("\n\nThe required schema:\n{schema}"));
            }
            let mut body = object! {
                "model" => &request.model, "max_tokens" => turn.max_tokens.unwrap_or(32000),
                "stream" => true, "messages" => messages(&turn.messages),
            };
            let mut output = Object::new();
            if let Some(schema) = turn.schema.as_ref().filter(|_| turn.strict) {
                output.insert(
                    "format".into(),
                    object! {"type" => "json_schema", "schema" => raw(schema)},
                );
            }
            if !turn.effort.is_empty() {
                output.insert("effort".into(), Value::from(&turn.effort));
                // Opus 4.6 to 4.8 think only when asked. Later models always accept adaptive thinking.
                js::set(&mut body, "thinking", object! {"type" => "adaptive"});
            }
            if !output.is_empty() {
                js::set(&mut body, "output_config", output);
            }
            if !system.is_empty() {
                let block = object! {"type" => "text", "text" => system, "cache_control" => object! {"type" => "ephemeral"}};
                js::set(&mut body, "system", vec![block]);
            }
            if !turn.tools.is_empty() {
                let tools: Vec<Value> = turn
                    .tools
                    .iter()
                    .map(|tool| {
                        let mut f = function(tool, "input_schema");
                        if let Value::Object(fields) = &mut f {
                            fields.remove("type");
                        }
                        f
                    })
                    .collect();
                js::set(&mut body, "tools", tools);
                if let Some(choice) = &turn.choice {
                    let selector = match (choice.name(), choice.mode()) {
                        (Some(name), _) => {
                            object! {"type" => "tool", "name" => name, "disable_parallel_tool_use" => true}
                        }
                        (None, "required") => object! {"type" => "any"},
                        (None, mode) => object! {"type" => mode},
                    };
                    js::set(&mut body, "tool_choice", selector);
                }
            }
            send(
                &self.endpoint,
                "/messages",
                auth,
                &request,
                body,
                Decoder::Anthropic,
            )
            .await
        })
    }
}

/// Parses tool arguments for replay. Anything but a JSON object becomes {}.
fn arguments(text: &str) -> Value {
    match js::parse(text) {
        Some(value @ Value::Object(_)) => value,
        _ => object! {},
    }
}

/// Merges consecutive messages of one role into a turn and marks the final
/// block as the cache breakpoint.
fn messages(messages: &[Message]) -> Vec<Value> {
    let mut turns: Vec<(&str, Vec<Value>)> = Vec::new();
    let mut add = |role: &'static str, blocks: Vec<Value>| match turns.last_mut() {
        Some((last, content)) if *last == role => content.extend(blocks),
        _ => turns.push((role, blocks)),
    };
    for message in messages {
        match message {
            Message::User { text } => add("user", vec![object! {"type" => "text", "text" => text}]),
            Message::Tool { id, output, .. } => add(
                "user",
                vec![object! {"type" => "tool_result", "tool_use_id" => id, "content" => output}],
            ),
            Message::Assistant {
                native: Some(native),
                ..
            } if native.protocol == Protocol::Anthropic => add(
                "assistant",
                native
                    .items
                    .iter()
                    .map(|item| Value::Raw(item.get().to_string()))
                    .collect(),
            ),
            Message::Assistant { text, calls, .. } => {
                let mut blocks = Vec::new();
                if !text.is_empty() {
                    blocks.push(object! {"type" => "text", "text" => text});
                }
                blocks.extend(calls.iter().map(|call| {
                    object! {"type" => "tool_use", "id" => &call.id, "name" => &call.name, "input" => arguments(&call.arguments)}
                }));
                add("assistant", blocks);
            }
        }
    }
    if let Some(last) = turns.last_mut().and_then(|(_, content)| content.last_mut()) {
        if let Value::Raw(text) = last {
            if let Some(block @ Value::Object(_)) = js::parse(text) {
                *last = block;
            }
        }
        js::set(last, "cache_control", object! {"type" => "ephemeral"});
    }
    turns
        .into_iter()
        .map(|(role, content)| object! {"role" => role, "content" => content})
        .collect()
}

/// One content block as it grows.
struct Block {
    fields: Value,
    /// Tool input streamed as JSON fragments.
    fragments: String,
    /// Streamed text fields, joined when the block stops.
    grown: BTreeMap<String, String>,
    /// The compact text of the input a tool block started with, if it had one.
    initial: Value,
}

const STOPS: [&str; 7] = [
    "end_turn",
    "tool_use",
    "stop_sequence",
    "max_tokens",
    "refusal",
    "pause_turn",
    "model_context_window_exceeded",
];

pub(crate) async fn decode_anthropic(stream: &mut Exchange) -> Result<Reply, Error> {
    let mut blocks: Vec<Block> = Vec::new();
    let mut open: HashSet<u64> = HashSet::new();
    let mut model = Value::Undefined;
    let mut usage = Object::new();
    let mut stop: Option<Value> = None;
    let mut repeated = false;
    let assign = |usage: &mut Object, source: &Value| {
        if let Some(fields) = source.object() {
            usage.extend(
                fields
                    .iter()
                    .map(|(key, value)| (key.clone(), value.clone())),
            );
        }
    };
    loop {
        let Some(frame) = stream.next().await? else {
            return Err(interrupted());
        };
        let data = &frame.data;
        let kind = data.at("type").str().unwrap_or("");
        let block = kind.starts_with("content_block_");
        let index = data.at("index").index().filter(|index| *index <= 4095);
        if (!data.at("index").undefined() || block) && index.is_none() {
            return Err(ProviderError::new("invalid block index", 200, "").into());
        }
        let index = index.unwrap_or(0);
        if stop.is_some() && block {
            return Err(invalid("content after stop reason"));
        }
        match kind {
            "message_start" => {
                model = data.at("message").at("model").clone();
                assign(&mut usage, data.at("message").at("usage"));
            }
            "content_block_start" => {
                let started = data.at("content_block");
                let kind = started.at("type").str().unwrap_or("");
                if started.object().is_none() || index != blocks.len() as u64 || kind.is_empty() {
                    return Err(invalid("invalid block start"));
                }
                if kind == "text" {
                    let Some(s) = started.at("text").str() else {
                        return Err(invalid("invalid initial text"));
                    };
                    stream.text(s);
                }
                let mut initial = Value::Undefined;
                if kind == "tool_use" {
                    let sent = js::member(&frame.raw, "content_block")
                        .and_then(|block| js::member(block, "input"));
                    if let Some(input) = sent {
                        initial = Value::String(js::compact(input));
                    }
                    // Parsing the event kept only the last of any repeated argument.
                    repeated = repeated || js::parse_unique(&frame.raw).is_err();
                }
                open.insert(index);
                blocks.push(Block {
                    fields: started.clone(),
                    fragments: String::new(),
                    grown: BTreeMap::new(),
                    initial,
                });
            }
            "content_block_delta" => {
                if !open.contains(&index) {
                    return Err(invalid("delta outside of open block"));
                }
                let b = &mut blocks[index as usize];
                let d = data.at("delta");
                let kind = d.at("type").str().unwrap_or("");
                let mut grow = |field: &str, fragment: &str| {
                    let grown = b
                        .grown
                        .entry(field.to_string())
                        .or_insert_with(|| b.fields.at(field).str().unwrap_or("").to_string());
                    grown.push_str(fragment);
                };
                match kind {
                    "text_delta" => {
                        let Some(s) = d
                            .at("text")
                            .str()
                            .filter(|_| b.fields.at("type").is("text"))
                        else {
                            return Err(invalid("invalid text delta"));
                        };
                        grow("text", s);
                        stream.text(s);
                    }
                    "input_json_delta" => {
                        let Some(s) = d
                            .at("partial_json")
                            .str()
                            .filter(|_| b.fields.at("type").is("tool_use"))
                        else {
                            return Err(invalid("invalid tool delta"));
                        };
                        let input = b.fields.at("input");
                        if !input.undefined()
                            && !input.object().is_some_and(|fields| fields.is_empty())
                        {
                            return Err(invalid("conflicting initial and streamed tool input"));
                        }
                        b.fragments.push_str(s);
                    }
                    "thinking_delta" | "signature_delta" => {
                        let field = kind.trim_end_matches("_delta");
                        grow(field, d.at(field).str().unwrap_or(""));
                    }
                    _ => {}
                }
            }
            "content_block_stop" => {
                if !open.remove(&index) {
                    return Err(invalid("unexpected block stop"));
                }
                let b = &mut blocks[index as usize];
                for (field, text) in std::mem::take(&mut b.grown) {
                    js::set(&mut b.fields, &field, text);
                }
                if b.fields.at("type").is("tool_use") && !b.fragments.is_empty() {
                    let input = arguments(&b.fragments);
                    js::set(&mut b.fields, "input", input);
                }
            }
            "message_delta" => {
                if stop.is_some() {
                    return Err(invalid("unexpected message after stop reason"));
                }
                let reason = data.at("delta").at("stop_reason");
                if reason.truthy() {
                    stop = Some(reason.clone());
                }
                assign(&mut usage, data.at("usage"));
            }
            "error" => {
                let failure = data.at("error");
                return Err(stream_error(
                    failure.at("message"),
                    "the provider reported an error",
                    failure.at("type"),
                ));
            }
            "message_stop" => {
                if !open.is_empty() {
                    return Err(invalid("unfinished content block"));
                }
                let reason = stop.as_ref().and_then(Value::str).unwrap_or("");
                if repeated && reason == "tool_use" {
                    return Err(invalid("duplicate JSON key in tool input"));
                }
                if !STOPS.contains(&reason) {
                    return Err(invalid("missing or unknown Messages stop reason"));
                }
                let mut text = String::new();
                let mut calls = Vec::new();
                let mut items = Vec::with_capacity(blocks.len());
                for b in &blocks {
                    if b.fields.at("type").is("text") {
                        text.push_str(b.fields.at("text").str().unwrap_or(""));
                    } else if b.fields.at("type").is("tool_use") {
                        let arguments = if b.fragments.is_empty() {
                            b.initial.clone()
                        } else {
                            Value::from(&b.fragments)
                        };
                        calls.push(LooseCall {
                            id: b.fields.at("id").clone(),
                            name: b.fields.at("name").clone(),
                            arguments,
                        });
                    }
                    items.push(b.fields.encode());
                }
                let finished = reason == "end_turn" || reason == "stop_sequence";
                if (reason == "tool_use" && calls.is_empty()) || (finished && !calls.is_empty()) {
                    return Err(invalid("inconsistent Messages stop reason"));
                }
                let incomplete = match reason {
                    "end_turn" | "stop_sequence" | "tool_use" => "",
                    "max_tokens" => "max_output_tokens",
                    other => other,
                };
                let usage = Value::Object(usage);
                return result(Draft {
                    text,
                    calls,
                    native: Some((Protocol::Anthropic, items)),
                    model,
                    stop: reason.into(),
                    incomplete: incomplete.into(),
                    input: usage.at("input_tokens").clone(),
                    output: usage.at("output_tokens").clone(),
                    cached: usage.at("cache_read_input_tokens").clone(),
                    cache_write: usage.at("cache_creation_input_tokens").clone(),
                });
            }
            _ => {}
        }
    }
}
