use std::collections::HashSet;

use serde_json::value::RawValue;

use crate::error::{Error, invalid};
use crate::transport::js::{self, MAX_SAFE, Value};
use crate::turn::{Call, Message, Native, Outcome, Protocol, Reply, Usage};

/// A decoded turn before validation. Fields hold raw JSON values because a
/// provider can send any type where the contract expects one.
pub(crate) struct Draft {
    pub text: String,
    pub calls: Vec<LooseCall>,
    /// The protocol and JSON text of each item to replay.
    pub native: Option<(Protocol, Vec<String>)>,
    pub model: Value,
    pub stop: Value,
    /// Why the turn is not complete, or empty.
    pub incomplete: String,
    pub input: Value,
    pub output: Value,
    pub cached: Value,
    pub cache_write: Value,
}

pub(crate) struct LooseCall {
    pub id: Value,
    pub name: Value,
    pub arguments: Value,
}

/// Checks the whole batch without rewriting the provider's argument strings.
fn validate_calls(calls: &[LooseCall]) -> Result<Vec<Call>, Error> {
    let mut ids = HashSet::new();
    let mut batch = Vec::with_capacity(calls.len());
    for call in calls {
        let (Some(id), Some(name)) = (call.id.str(), call.name.str()) else {
            return Err(invalid("missing or invalid tool identity"));
        };
        if [id, name]
            .iter()
            .any(|value| js::blank(value) || value.chars().any(|c| c < ' ' || c == '\u{7f}'))
        {
            return Err(invalid("missing or invalid tool identity"));
        }
        if !ids.insert(id) {
            return Err(invalid("duplicate tool call ID"));
        }
        let Some(arguments) = call.arguments.str() else {
            return Err(invalid("missing tool arguments"));
        };
        match js::parse(arguments) {
            None => return Err(invalid("invalid JSON tool arguments")),
            Some(Value::Object(_)) => {}
            Some(_) => return Err(invalid("expected object tool arguments")),
        }
        batch.push(Call {
            id: id.into(),
            name: name.into(),
            arguments: arguments.into(),
        });
    }
    Ok(batch)
}

/// Reads an optional token count. Absent is allowed; anything else must be a
/// non-negative safe integer.
fn count(value: &Value) -> Result<Option<u64>, Error> {
    if value.absent() {
        return Ok(None);
    }
    value
        .index()
        .map(Some)
        .ok_or_else(|| invalid("invalid token usage"))
}

/// Normalizes a provider outcome. Incomplete results never carry executable
/// calls or native call replay.
pub(crate) fn result(draft: Draft) -> Result<Reply, Error> {
    let stop = draft.stop.str().filter(|stop| !stop.is_empty());
    let (Some(stop), true) = (stop, draft.model.absent() || draft.model.str().is_some()) else {
        return Err(invalid("invalid provider metadata"));
    };
    let incomplete = draft.incomplete.as_str();
    let calls = if incomplete.is_empty() {
        validate_calls(&draft.calls)?
    } else {
        Vec::new()
    };
    let outcome = match incomplete {
        "refusal" | "content_filter" => Outcome::Refused,
        "pause_turn" => Outcome::Paused,
        "" if calls.is_empty() => Outcome::Text,
        "" => Outcome::Tools,
        _ => Outcome::Truncated,
    };
    let known = count(&draft.input)?;
    let output = count(&draft.output)?;
    let cached = count(&draft.cached)?.unwrap_or(0);
    let writes = count(&draft.cache_write)?.unwrap_or(0);
    let mut input = known.unwrap_or(0);
    if matches!(draft.native, Some((Protocol::Anthropic, _))) {
        input = input.saturating_add(cached).saturating_add(writes);
    }
    if input > MAX_SAFE || (known.is_some() && cached > input) {
        return Err(invalid("inconsistent token usage"));
    }
    let mut native = None;
    if let Some((protocol, items)) = draft.native {
        if incomplete.is_empty() || (outcome == Outcome::Paused && draft.calls.is_empty()) {
            let items = items
                .into_iter()
                .map(RawValue::from_string)
                .collect::<Result<_, _>>();
            native = Some(Native {
                protocol,
                items: items.map_err(|_| invalid("invalid provider item"))?,
            });
        }
    }
    let usage = match (known, output) {
        (Some(_), Some(output)) => Some(Usage {
            input,
            output,
            cached,
            cache_write: (writes > 0).then_some(writes),
        }),
        _ => None,
    };
    Ok(Reply {
        text: draft.text.clone(),
        calls: calls.clone(),
        message: Message::Assistant {
            text: draft.text,
            calls,
            native,
        },
        outcome,
        stop: Some(stop.to_string()),
        usage,
        model: draft.model.str().map(str::to_string),
        request_id: None,
    })
}
