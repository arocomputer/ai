//! The portable fixtures in ../fixtures hold this client to the same behavior
//! as the TypeScript and Go ones. See ../fixtures/README.md for the rules.

mod common;

use std::collections::BTreeMap;
use std::sync::atomic::{AtomicU32, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};

use ai::http::Response;
use ai::{
    Callback, Error, Json, Message, Options, Outcome, Protocol, Reply, StreamEvent, Turn, Usage,
    answer, overflowed,
};
use common::{body, load, path, protocol, reply, scripted, transport, turn, wire};
use serde_json::{Value, json};

struct Contract {
    request: Turn,
    text: String,
    calls: Vec<ai::Call>,
    usage: Usage,
}

fn contract() -> Contract {
    let c = load("contract");
    Contract {
        request: turn(&c["request"]),
        text: c["expected"]["text"].as_str().unwrap().into(),
        calls: serde_json::from_value(c["expected"]["calls"].clone()).unwrap(),
        usage: serde_json::from_value(c["expected"]["usage"].clone()).unwrap(),
    }
}

/// Runs a turn through the stream, returning the joined deltas and the result.
async fn run(client: &ai::Client, turn: Turn) -> (String, Result<Reply, Error>) {
    let mut stream = client.stream(turn);
    let mut deltas = String::new();
    while let Some(event) = stream.next().await {
        match event {
            Ok(StreamEvent::Text(text)) => deltas.push_str(&text),
            Ok(StreamEvent::Reply(reply)) => return (deltas, Ok(*reply)),
            Err(error) => return (deltas, Err(error)),
        }
    }
    panic!("the stream ended without a reply or a failure");
}

#[tokio::test]
async fn portable_turns() {
    let c = contract();
    for f in load("turns").as_array().unwrap() {
        let name = f["protocol"].as_str().unwrap();
        let events = f["events"].as_array().unwrap().clone();
        let whole = wire(&events);
        let cut = wire(&events[..events.len() - 1]);
        let (want_path, limit) = (
            f["path"].as_str().unwrap().to_string(),
            f["limit"].as_str().unwrap().to_string(),
        );
        let sent = Arc::new(AtomicUsize::new(0));
        let count = sent.clone();
        let client = scripted(protocol(&f["protocol"]), move |request| {
            assert_eq!(path(&request), want_path);
            assert_eq!(body(&request)[&limit], 128);
            let stream = if count.fetch_add(1, Ordering::SeqCst) == 0 {
                whole.clone()
            } else {
                cut.clone()
            };
            async move { Ok(reply(200, stream)) }
        });
        let (deltas, got) = run(&client, c.request.clone()).await;
        let got = got.unwrap_or_else(|error| panic!("{name}: {error:?}"));
        assert_eq!(
            (got.outcome, deltas.as_str(), got.text.as_str()),
            (Outcome::Tools, c.text.as_str(), c.text.as_str()),
            "{name}"
        );
        assert_eq!(
            (got.calls, got.usage),
            (c.calls.clone(), Some(c.usage)),
            "{name}"
        );
        // Without the final event the tool call looks complete, and must not be exposed.
        let error = client.generate(c.request.clone()).await.expect_err(name);
        assert_eq!(error.code(), "stream_interrupted", "{name}");
    }
}

#[tokio::test]
async fn portable_boundaries() {
    let c = contract();
    for f in load("boundaries").as_array().unwrap() {
        let name = format!(
            "{}/{}",
            f["protocol"].as_str().unwrap(),
            f["name"].as_str().unwrap()
        );
        let chunks: String = f["chunks"]
            .as_array()
            .map(|chunks| chunks.iter().map(|c| c.as_str().unwrap()).collect())
            .unwrap_or_default();
        let stream = chunks + &wire(f["events"].as_array().map_or(&[][..], Vec::as_slice));
        let client = scripted(protocol(&f["protocol"]), move |_| {
            let stream = stream.clone();
            async move { Ok(reply(200, stream)) }
        });
        let expected = f["expected"].as_str().unwrap();
        if expected == "cancelled" {
            // Cancelling is dropping: after the first text nothing more may arrive.
            let mut stream = client.stream(c.request.clone());
            assert!(
                matches!(stream.next().await, Some(Ok(StreamEvent::Text(_)))),
                "{name}"
            );
            drop(stream);
            continue;
        }
        let got = client.generate(c.request.clone()).await;
        if expected == "error" {
            assert!(matches!(got, Err(Error::Provider(_))), "{name}: {got:?}");
            continue;
        }
        let got = got.unwrap_or_else(|error| panic!("{name}: {error:?}"));
        assert_eq!(got.outcome.as_str(), expected, "{name}");
        assert_eq!(got.calls.len(), usize::from(expected == "tools"), "{name}");
        let Message::Assistant { native, .. } = &got.message else {
            panic!("{name}: not an assistant message")
        };
        if f["noReplay"] == true {
            assert!(native.is_none(), "{name}: unsafe replay");
        }
        if let Some(usage) = f.get("usage") {
            assert_eq!(
                got.usage,
                serde_json::from_value::<Option<Usage>>(usage.clone()).unwrap(),
                "{name}"
            );
        }
    }
}

#[tokio::test]
async fn portable_replay() {
    let c = contract();
    let turns = load("turns");
    for f in load("replay").as_array().unwrap() {
        let name = f["protocol"].as_str().unwrap();
        let events = turns
            .as_array()
            .unwrap()
            .iter()
            .find(|t| t["protocol"] == f["protocol"])
            .unwrap()["events"]
            .as_array()
            .unwrap();
        let prefix = f["prefix"].as_array().unwrap();
        let frames: Vec<Value> = if name == "anthropic" {
            let shifted = events[1..].iter().cloned().map(|mut event| {
                if let Some(index) = event.get("index").and_then(Value::as_u64) {
                    event["index"] = json!(index + 1);
                }
                event
            });
            events[..1]
                .iter()
                .chain(prefix)
                .cloned()
                .chain(shifted)
                .collect()
        } else {
            prefix.iter().chain(events).cloned().collect()
        };
        let stream = wire(&frames);
        let last = Arc::new(Mutex::new(Value::Null));
        let seen = last.clone();
        let client = scripted(protocol(&f["protocol"]), move |request| {
            *seen.lock().unwrap() = body(&request);
            let stream = stream.clone();
            async move { Ok(reply(200, stream)) }
        });
        let first = client
            .generate(c.request.clone())
            .await
            .unwrap_or_else(|error| panic!("{name}: {error:?}"));
        let mut next = c.request.clone();
        next.messages.push(first.message.clone());
        next.messages.push(answer(
            &ai::Call {
                id: "a".into(),
                name: "lookup".into(),
                arguments: String::new(),
            },
            "ok",
        ));
        client
            .generate(next)
            .await
            .unwrap_or_else(|error| panic!("{name}: {error:?}"));
        let sent = last.lock().unwrap()[f["field"].as_str().unwrap()]
            .as_array()
            .unwrap()[1..]
            .to_vec();
        assert_eq!(Value::Array(sent), f["suffix"], "{name}");
    }
}

const TERMINAL: [(&str, &str); 3] = [
    (
        "responses",
        "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n",
    ),
    (
        "completions",
        "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n",
    ),
    (
        "messages",
        "data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n",
    ),
];

#[tokio::test]
async fn portable_requests() {
    // Rust's types can't hold a negative retry count or a fractional token budget.
    let inexpressible = ["negative retry count", "fractional output budget"];
    for f in load("requests").as_array().unwrap() {
        let name = f["name"].as_str().unwrap();
        if inexpressible.contains(&name) {
            continue;
        }
        let option = |key: &str| {
            f["options"]
                .get(key)
                .and_then(Value::as_str)
                .unwrap_or_default()
                .to_string()
        };
        let requests = Arc::new(AtomicUsize::new(0));
        let (count, want) = (requests.clone(), f.clone());
        let options = Options {
            key: f["options"]
                .get("key")
                .and_then(Value::as_str)
                .map_or(ai::Key::None, Into::into),
            base_url: option("baseURL"),
            protocol: f["options"].get("protocol").map(protocol),
            namespace: option("namespace"),
            app: option("app"),
            retries: f["options"]
                .get("retries")
                .and_then(Value::as_u64)
                .unwrap_or(0) as u32,
            transport: transport(move |request| {
                count.fetch_add(1, Ordering::SeqCst);
                let headers: BTreeMap<String, String> = request.headers.iter().cloned().collect();
                assert_eq!(
                    headers.len(),
                    request.headers.len(),
                    "{}: a header was sent twice",
                    want["name"]
                );
                assert_eq!(request.url, want["url"], "{}", want["name"]);
                assert_eq!(json!(headers), want["headers"], "{}", want["name"]);
                assert_eq!(body(&request), want["body"], "{}", want["name"]);
                let route = request.url.rsplit('/').next().unwrap().to_string();
                let stream = TERMINAL.iter().find(|(name, _)| *name == route).unwrap().1;
                async move { Ok(Response::new(200, stream)) }
            }),
            ..Default::default()
        };
        // Only the request is compared. A forced tool choice rejects this text reply.
        let result = match ai::connect(f["connect"].as_str().unwrap(), options) {
            Ok(client) => client.generate(turn(&f["turn"])).await.map(|_| ()),
            Err(error) => Err(error),
        };
        let sent = requests.load(Ordering::SeqCst);
        if f["rejected"] == true {
            assert!(
                result.is_err() && sent == 0,
                "{name}: {result:?} after {sent} requests"
            );
        } else {
            assert_eq!(sent, 1, "{name}: {result:?}");
        }
    }
}

#[tokio::test]
async fn portable_errors() {
    for f in load("errors").as_array().unwrap() {
        let name = f["name"].as_str().unwrap();
        let connect = |retries: u32| {
            let f = f.clone();
            let options = Options {
                key: "k".into(),
                base_url: "https://example.invalid/v1".into(),
                protocol: Some(f.get("protocol").map_or(Protocol::Chat, protocol)),
                retries,
                transport: transport(move |_| {
                    let response = match f.get("status").and_then(Value::as_u64) {
                        Some(status) => {
                            let headers = f
                                .get("headers")
                                .and_then(Value::as_object)
                                .cloned()
                                .unwrap_or_default();
                            headers.iter().fold(
                                reply(status as u16, f["body"].as_str().unwrap()),
                                |response, (name, value)| {
                                    response.with_header(name, value.as_str().unwrap())
                                },
                            )
                        }
                        None => {
                            let chunks: String = f
                                .get("chunks")
                                .and_then(Value::as_array)
                                .map(|c| c.iter().map(|c| c.as_str().unwrap()).collect())
                                .unwrap_or_default();
                            let hex = f.get("hex").and_then(Value::as_str).unwrap_or_default();
                            let raw = (0..hex.len())
                                .step_by(2)
                                .map(|i| u8::from_str_radix(&hex[i..i + 2], 16).unwrap());
                            reply(
                                200,
                                chunks
                                    .into_bytes()
                                    .into_iter()
                                    .chain(raw)
                                    .collect::<Vec<u8>>(),
                            )
                        }
                    };
                    async move { Ok(response) }
                }),
                ..Default::default()
            };
            ai::connect("custom/fixture", options).unwrap()
        };
        let turn = Turn {
            messages: vec![ai::user("Look it up")],
            ..Default::default()
        };
        let error = connect(0).generate(turn.clone()).await.expect_err(name);
        let Error::Provider(failure) = &error else {
            panic!("{name}: expected a provider error, got {error:?}")
        };
        let want = &f["expected"];
        assert_eq!(failure.status as u64, want["status"], "{name}");
        assert_eq!(failure.code, want["code"].as_str().unwrap(), "{name}");
        assert_eq!(failure.message, want["message"].as_str().unwrap(), "{name}");
        assert_eq!(
            failure.detail.as_deref(),
            want.get("detail")
                .and_then(Value::as_str)
                .filter(|d| !d.is_empty()),
            "{name}"
        );
        assert_eq!(
            failure.wait.map(|wait| wait.as_millis() as u64),
            want.get("wait").and_then(Value::as_u64),
            "{name}"
        );
        assert_eq!(overflowed(&error), want["overflowed"], "{name}");
        // Allow one retry and cancel at its notification, by dropping the turn.
        // A wait of zero can finish the retry in the same poll, so the flag
        // says whether one began, not which branch won.
        let notified = Arc::new(tokio::sync::Notify::new());
        let began = Arc::new(std::sync::atomic::AtomicBool::new(false));
        let (notify, flag) = (notified.clone(), began.clone());
        let retrying = Turn {
            on_retry: Some(Callback::new(move |_| {
                flag.store(true, std::sync::atomic::Ordering::SeqCst);
                notify.notify_one();
            })),
            ..turn
        };
        let client = connect(1);
        tokio::select! {
            result = client.generate(retrying) => assert!(result.is_err(), "{name}"),
            _ = notified.notified() => {}
        }
        let retried = began.load(std::sync::atomic::Ordering::SeqCst);
        assert_eq!(retried, want["retried"], "{name}");
    }
}

/// Replays each portable turn across 1,200 reproducible network splits. Seeds
/// use the generator in ../test/fragmentation.test.ts, so every client sees
/// the same bytes. A third of the streams are whole, a third are cut short
/// and a third carry one invalid byte.
#[tokio::test]
async fn fragmentation() {
    let c = contract();
    for f in load("turns").as_array().unwrap() {
        let name = f["protocol"].as_str().unwrap();
        let events = f["events"].as_array().unwrap().clone();
        let seed = Arc::new(AtomicU32::new(1));
        let current = seed.clone();
        let client = scripted(protocol(&f["protocol"]), move |_| {
            let seed = current.load(Ordering::SeqCst);
            let mut state = seed;
            let mut next = |n: usize| {
                state = state.wrapping_mul(1664525).wrapping_add(1013904223);
                (state as f64 / 4294967296.0 * n as f64) as usize
            };
            let mut data = Vec::new();
            for event in &events {
                let newline = ["\n", "\r", "\r\n"][next(3)];
                data.extend_from_slice(
                    format!(": keepalive{newline}data: {event}{newline}{newline}").as_bytes(),
                );
            }
            let mut end = data.len();
            match seed % 3 {
                2 => {
                    let at = next(data.len() - 4);
                    data[at] = 0xff;
                }
                1 => end = next(data.len() - 3),
                _ => {}
            }
            let mut chunks = Vec::new();
            let mut i = 0;
            while i < end {
                let j = (i + 1 + next(63)).min(end);
                chunks.push(data[i..j].to_vec());
                i = j;
            }
            async move { Ok(Response::chunks(200, chunks)) }
        });
        for n in 1..=1200u32 {
            seed.store(n, Ordering::SeqCst);
            let (text, got) = run(&client, c.request.clone()).await;
            if n % 3 != 0 {
                assert!(
                    matches!(got, Err(Error::Provider(_))),
                    "{name} seed {n}: {got:?}"
                );
                continue;
            }
            let got = got.unwrap_or_else(|error| panic!("{name} seed {n}: {error:?}"));
            assert_eq!(
                (text.as_str(), &got.calls, got.usage),
                (c.text.as_str(), &c.calls, Some(c.usage)),
                "{name} seed {n}"
            );
        }
    }
}

#[tokio::test]
async fn portable_answers() {
    for f in load("answers").as_array().unwrap() {
        let name = f["name"].as_str().unwrap();
        let event =
            json!({"choices": [{"delta": {"content": f["text"]}, "finish_reason": "stop"}]});
        let client = scripted(Protocol::Chat, move |_| {
            let stream = wire(std::slice::from_ref(&event));
            async move { Ok(Response::new(200, stream)) }
        });
        let parsed = Arc::new(AtomicUsize::new(0));
        let count = parsed.clone();
        let want = Json::with(json!({"type": "object"}), move |answer| {
            count.fetch_add(1, Ordering::SeqCst);
            Ok(serde_json::from_str::<Value>(answer)?)
        });
        let turn = Turn {
            messages: vec![ai::user("Which port?")],
            ..Default::default()
        };
        let got = client.parse(turn, want).await;
        if f["accepted"] == true {
            assert!(got.is_ok(), "{name}: {got:?}");
        } else {
            // A rejected answer never reaches the application's parser, and keeps its reply.
            let Err(Error::Answer(rejected)) = got else {
                panic!("{name}: accepted")
            };
            assert_eq!(
                (parsed.load(Ordering::SeqCst), rejected.reply.text.as_str()),
                (0, f["text"].as_str().unwrap()),
                "{name}"
            );
        }
    }
}
