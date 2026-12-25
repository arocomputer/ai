use std::collections::BTreeMap;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use serde_json::json;
use tokio::time::Instant;

use crate::client::connect::Client;
use crate::client::retry::random;
use crate::error::Error;
use crate::transport::js::{self, Value};
use crate::turn::{Callback, Choice, Outcome, Reply, Tool, Turn, answer, user};

/// One behavior [`Client::probe`] can exercise.
#[derive(Clone, Copy, Debug, PartialEq, Eq, PartialOrd, Ord, Hash)]
#[non_exhaustive]
pub enum ProbeCheck {
    Streaming,
    Instructions,
    Structured,
    Tools,
    MultiTurn,
    Recovery,
    Context,
}

/// Selects checks. Each sends one synthetic turn, or two for `multi_turn` and
/// `recovery`. `context` is the number of filler words between a marker and
/// the question, from 1 to 16384.
#[derive(Clone, Debug, Default)]
pub struct ProbeOptions {
    pub streaming: bool,
    pub instructions: bool,
    pub structured: bool,
    pub tools: bool,
    pub multi_turn: bool,
    pub recovery: bool,
    pub context: Option<u32>,
    pub session: String,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ProbeStatus {
    Pass,
    Fail,
    /// The request itself failed, so the check says nothing about the model.
    Error,
}

/// Why a check did not pass.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
#[non_exhaustive]
pub enum ProbeReason {
    Text,
    Stream,
    Json,
    Call,
    Incomplete,
    InvalidTurn,
    Request,
}

/// What one check observed. It never holds response text or provider error messages.
#[derive(Clone, Debug, PartialEq)]
pub struct ProbeResult {
    pub status: ProbeStatus,
    pub reason: Option<ProbeReason>,
    pub http_status: Option<u16>,
    pub turns: u32,
    pub elapsed: Duration,
    /// Time until the first text.
    pub first_text: Option<Duration>,
    /// Tokens across the check. `None` unless every turn reported them.
    pub input: Option<u64>,
    pub output: Option<u64>,
}

fn marker() -> u64 {
    10000 + random() % 90000
}

/// Whether `text` is a JSON object with exactly this integer field.
fn matches(text: &str, key: &str, expected: u64) -> bool {
    match js::parse_unique(text) {
        Ok(Value::Object(fields)) => {
            fields.len() == 1
                && fields
                    .get(key)
                    .is_some_and(|value| value.same(&Value::from(expected)))
        }
        _ => false,
    }
}

fn integer_field(key: &str) -> serde_json::Value {
    json!({"type": "object", "properties": {key: {"type": "integer"}}, "required": [key], "additionalProperties": false})
}

/// Runs the turns of one check and measures them.
struct Meter<'a> {
    client: &'a Client,
    session: &'a str,
    start: Instant,
    turns: u32,
    first_text: Arc<Mutex<Option<Duration>>>,
    /// The token counts so far, until a turn reports none.
    usage: Option<(u64, u64)>,
}

impl Meter<'_> {
    /// Sends one turn and returns its reply with the text that streamed.
    async fn turn(&mut self, mut turn: Turn) -> Result<(Reply, String), Error> {
        self.turns += 1;
        turn.session = self.session.to_string();
        if !self.client.plan() {
            turn.max_tokens = Some(256);
        }
        let deltas = Arc::new(Mutex::new(String::new()));
        let (sink, first, start) = (deltas.clone(), self.first_text.clone(), self.start);
        let on_text = Callback::new(move |delta: &str| {
            first
                .lock()
                .unwrap()
                .get_or_insert_with(|| start.elapsed().max(Duration::from_nanos(1)));
            sink.lock().unwrap().push_str(delta);
        });
        let reply = self.client.run(turn, Some(on_text)).await?;
        self.usage = match (self.usage, reply.usage) {
            (Some((input, output)), Some(usage)) => {
                Some((input + usage.input, output + usage.output))
            }
            _ => None,
        };
        let text = deltas.lock().unwrap().clone();
        Ok((reply, text))
    }
}

/// Checks a tool choice without executing any proposed call or sending
/// application data. It returns why the check failed, if it did.
async fn probe_tools(
    check: ProbeCheck,
    meter: &mut Meter<'_>,
    revision: u64,
) -> Result<Option<ProbeReason>, Error> {
    let actions = vec![
        Tool::new(
            "read_size",
            "Get the build size in bytes.",
            integer_field("revision"),
        ),
        Tool::new(
            "read_port",
            "Get the preview port number.",
            integer_field("revision"),
        ),
    ];
    let mut messages = vec![user(format!(
        "Look up the preview port for revision {revision}. Use the matching tool exactly once. If a revision is stale, retry with the replacement. After success reply only with the port number."
    ))];
    let turn = Turn {
        messages: messages.clone(),
        tools: actions.clone(),
        choice: Some(Choice::Required),
        ..Default::default()
    };
    let (reply, _) = meter.turn(turn).await?;
    if !reply.outcome.complete() {
        return Ok(Some(ProbeReason::Incomplete));
    }
    let call = match reply.calls.as_slice() {
        [call]
            if reply.outcome == Outcome::Tools
                && call.name == "read_port"
                && matches(&call.arguments, "revision", revision) =>
        {
            call
        }
        _ => return Ok(Some(ProbeReason::Call)),
    };
    if check == ProbeCheck::Tools {
        return Ok(None);
    }
    let retry = check == ProbeCheck::Recovery;
    let expected = if retry {
        revision + 1
    } else {
        1024 + marker() % 8000
    };
    let output = if retry {
        format!("Error: stale revision. Retry with revision {expected}.")
    } else {
        format!("{{\"port\":{expected}}}")
    };
    messages.push(reply.message.clone());
    messages.push(answer(call, output));
    let choice = Some(if retry {
        Choice::Required
    } else {
        Choice::None
    });
    let (next, _) = meter
        .turn(Turn {
            messages,
            tools: actions,
            choice,
            ..Default::default()
        })
        .await?;
    if !next.outcome.complete() {
        return Ok(Some(ProbeReason::Incomplete));
    }
    if !retry {
        let answered =
            next.outcome == Outcome::Text && js::trim(&next.text) == expected.to_string();
        return Ok((!answered).then_some(ProbeReason::Text));
    }
    let corrected = matches!(next.calls.as_slice(), [again] if next.outcome == Outcome::Tools && again.name == call.name && matches(&again.arguments, "revision", expected));
    Ok((!corrected).then_some(ProbeReason::Call))
}

async fn exercise(
    check: ProbeCheck,
    meter: &mut Meter<'_>,
    padding: u32,
) -> Result<Option<ProbeReason>, Error> {
    let value = marker();
    if matches!(
        check,
        ProbeCheck::Tools | ProbeCheck::MultiTurn | ProbeCheck::Recovery
    ) {
        return probe_tools(check, meter, value).await;
    }
    let mut turn = Turn {
        messages: vec![user(format!("Reply with only this number: {value}"))],
        ..Default::default()
    };
    match check {
        ProbeCheck::Instructions => {
            turn.instructions =
                "Reply only with the first number from the user, without explanation.".into();
            turn.messages = vec![user(format!("{value} and {}", value + 1))];
        }
        ProbeCheck::Structured => {
            turn.messages = vec![user(format!(
                "Return a JSON object containing only the integer revision {value} under the key \"revision\"."
            ))];
            (turn.schema, turn.strict) = (Some(integer_field("revision")), true);
        }
        ProbeCheck::Context => {
            let filler = "padding ".repeat(padding as usize);
            turn.messages = vec![user(format!(
                "The reference number is {value}.\n{filler}\nReturn just the reference number from the start."
            ))];
        }
        _ => {}
    }
    let structured = turn.schema.is_some();
    let (reply, deltas) = meter.turn(turn).await?;
    Ok(if reply.outcome != Outcome::Text {
        Some(ProbeReason::Incomplete)
    } else if check == ProbeCheck::Streaming && (deltas.is_empty() || deltas != reply.text) {
        Some(ProbeReason::Stream)
    } else if structured {
        (!matches(&reply.text, "revision", value)).then_some(ProbeReason::Json)
    } else {
        (js::trim(&reply.text) != value.to_string()).then_some(ProbeReason::Text)
    })
}

impl Client {
    /// Exercises the selected behaviors against the connected model with
    /// synthetic turns of at most 256 output tokens, except on ChatGPT plans,
    /// which set their own limit. Results describe this run only. It fails
    /// only for invalid options; a failed check is a result, not an error.
    pub async fn probe(
        &self,
        options: ProbeOptions,
    ) -> Result<BTreeMap<ProbeCheck, ProbeResult>, Error> {
        if options
            .context
            .is_some_and(|words| !(1..=16384).contains(&words))
        {
            return Err(Error::config("context must be 1 to 16384 filler words"));
        }
        let selected: Vec<ProbeCheck> = [
            (ProbeCheck::Streaming, options.streaming),
            (ProbeCheck::Instructions, options.instructions),
            (ProbeCheck::Structured, options.structured),
            (ProbeCheck::Tools, options.tools),
            (ProbeCheck::MultiTurn, options.multi_turn),
            (ProbeCheck::Recovery, options.recovery),
            (ProbeCheck::Context, options.context.is_some()),
        ]
        .into_iter()
        .filter_map(|(check, on)| on.then_some(check))
        .collect();
        if selected.is_empty() {
            return Err(Error::config("select at least one probe"));
        }
        let mut results = BTreeMap::new();
        for check in selected {
            let mut meter = Meter {
                client: self,
                session: &options.session,
                start: Instant::now(),
                turns: 0,
                first_text: Arc::new(Mutex::new(None)),
                usage: Some((0, 0)),
            };
            let outcome = exercise(check, &mut meter, options.context.unwrap_or(0)).await;
            let (status, reason) = match &outcome {
                Ok(None) => (ProbeStatus::Pass, None),
                Ok(Some(reason)) => (ProbeStatus::Fail, Some(*reason)),
                Err(error) if error.code() == "invalid_turn" => {
                    (ProbeStatus::Fail, Some(ProbeReason::InvalidTurn))
                }
                Err(_) => (ProbeStatus::Error, Some(ProbeReason::Request)),
            };
            let usage = meter.usage.filter(|_| outcome.is_ok());
            let first_text = *meter.first_text.lock().unwrap();
            results.insert(
                check,
                ProbeResult {
                    status,
                    reason,
                    http_status: outcome
                        .as_ref()
                        .err()
                        .map(Error::status)
                        .filter(|status| *status != 0),
                    turns: meter.turns,
                    elapsed: meter.start.elapsed(),
                    first_text,
                    input: usage.map(|(input, _)| input),
                    output: usage.map(|(_, output)| output),
                },
            );
        }
        Ok(results)
    }
}
