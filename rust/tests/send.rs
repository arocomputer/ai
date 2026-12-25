//! What every request goes through: credentials, byte limits, deadlines,
//! cancellation, retries and damaged streams.

mod common;

use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use ai::http::Response;
use ai::{
    Callback, Error, Key, Limits, Options, Outcome, Protocol, ProviderError, Reply, Request,
    RetryEvent, RetryPolicy, Stats, StreamEvent, Timeout, Turn, retry,
};
use common::{COMPLETED, broken, connect, hello, reply, scripted, stalled, text_delta, transport};
use serde_json::{Value, json};

#[tokio::test]
async fn a_rejected_key_is_renewed_once() {
    let keys = Arc::new(Mutex::new(Vec::new()));
    let renewals = Arc::new(AtomicUsize::new(0));
    let (seen, renewed) = (keys.clone(), renewals.clone());
    let key = Key::supply(move |renew| {
        if renew {
            renewed.fetch_add(1, Ordering::SeqCst);
        }
        async move { Ok(if renew { "new" } else { "old" }.to_string()) }
    });
    let client = connect(
        Options {
            key,
            ..Default::default()
        },
        move |request| {
            let mut keys = seen.lock().unwrap();
            keys.push(request.header("authorization").unwrap().to_string());
            let response = if keys.len() == 1 {
                reply(401, "")
            } else {
                reply(200, COMPLETED).with_header("x-request-id", "req-2")
            };
            async move { Ok(response) }
        },
    );
    let stats = Arc::new(Mutex::new(Stats::default()));
    let sink = stats.clone();
    let turn = Turn {
        on_stats: Some(Callback::new(move |stats: &Stats| {
            *sink.lock().unwrap() = stats.clone()
        })),
        ..hello()
    };
    let got = client.generate(turn).await.unwrap();
    assert_eq!(*keys.lock().unwrap(), ["Bearer old", "Bearer new"]);
    assert_eq!(renewals.load(Ordering::SeqCst), 1);
    // Explicit zero usage is known, and the diagnostics cover both requests.
    let stats = stats.lock().unwrap();
    assert!(got.usage.is_some() && got.request_id.as_deref() == Some("req-2"));
    assert_eq!(
        (stats.requests, stats.request_id.as_deref(), stats.outcome),
        (2, Some("req-2"), Some(Outcome::Text))
    );
    assert!(
        stats.sent > 0 && stats.received == COMPLETED.len() as u64,
        "{stats:?}"
    );
}

#[tokio::test]
async fn a_second_rejection_and_a_failed_renewal_stop() {
    let requests = Arc::new(AtomicUsize::new(0));
    let count = requests.clone();
    let rejecting = move |_| {
        count.fetch_add(1, Ordering::SeqCst);
        async { Ok(reply(401, "")) }
    };
    let client = connect(
        Options {
            key: Key::supply(|_| async { Ok("k".to_string()) }),
            ..Default::default()
        },
        rejecting.clone(),
    );
    let error = client.generate(hello()).await.unwrap_err();
    assert_eq!(
        (error.status(), requests.swap(0, Ordering::SeqCst)),
        (401, 2)
    );
    let key = Key::supply(|renew| async move {
        if renew {
            Err("sign in again".into())
        } else {
            Ok("k".to_string())
        }
    });
    let error = connect(
        Options {
            key,
            ..Default::default()
        },
        rejecting,
    )
    .generate(hello())
    .await
    .unwrap_err();
    assert!(
        matches!(&error, Error::Key(source) if source.to_string() == "sign in again"),
        "{error:?}"
    );
    assert_eq!(requests.load(Ordering::SeqCst), 1);
}

#[tokio::test]
async fn byte_limits_stop_without_retrying() {
    let cases = [
        (
            "event",
            Limits {
                event: 64,
                ..Default::default()
            },
            200,
            format!("data: {}", "x".repeat(64)),
        ),
        (
            "response",
            Limits {
                response: 64,
                ..Default::default()
            },
            200,
            ": keep-alive\n\n".repeat(8),
        ),
        (
            "error",
            Limits {
                error: 64,
                ..Default::default()
            },
            503,
            "x".repeat(65),
        ),
    ];
    for (name, limits, status, text) in cases {
        let requests = Arc::new(AtomicUsize::new(0));
        let count = requests.clone();
        let client = connect(
            Options {
                limits,
                retries: 2,
                ..Default::default()
            },
            move |_| {
                count.fetch_add(1, Ordering::SeqCst);
                let response = reply(status, &text);
                async move { Ok(response) }
            },
        );
        let error = client.generate(hello()).await.unwrap_err();
        assert_eq!(
            (error.code(), requests.load(Ordering::SeqCst)),
            (format!("{name}_limit").as_str(), 1)
        );
    }
    // CRLF bytes count toward the event limit, and a request over budget never asks for a key.
    let limits = Limits {
        event: 8,
        ..Default::default()
    };
    let client = connect(
        Options {
            limits,
            ..Default::default()
        },
        |_| async { Ok(reply(200, format!(": 12345\r\n\r\n{COMPLETED}"))) },
    );
    assert_eq!(
        client.generate(hello()).await.unwrap_err().code(),
        "event_limit"
    );
    let key = Key::supply(|_| async { panic!("key lookup") });
    let limits = Limits {
        request: 16,
        ..Default::default()
    };
    let client = connect(
        Options {
            key,
            limits,
            ..Default::default()
        },
        |_| async { panic!("request sent") },
    );
    assert_eq!(
        client.generate(hello()).await.unwrap_err().code(),
        "request_limit"
    );
}

#[tokio::test]
async fn each_phase_has_its_own_deadline() {
    let short = Some(Duration::from_millis(20));
    let pending = |_| std::future::pending();
    let client = connect(
        Options {
            timeout: Timeout {
                first_byte: short,
                ..Default::default()
            },
            ..Default::default()
        },
        pending,
    );
    assert_eq!(
        client.generate(hello()).await.unwrap_err().code(),
        "first_byte_timeout"
    );
    // Headers alone don't satisfy the first-byte deadline. Data starts the idle one.
    let dropped = Arc::new(AtomicBool::new(false));
    let flag = dropped.clone();
    let client = connect(
        Options {
            timeout: Timeout {
                first_byte: short,
                ..Default::default()
            },
            ..Default::default()
        },
        move |_| {
            let response = stalled("", &flag);
            async move { Ok(response) }
        },
    );
    assert_eq!(
        client.generate(hello()).await.unwrap_err().code(),
        "first_byte_timeout"
    );
    assert!(
        dropped.load(Ordering::SeqCst),
        "the stalled response was kept open"
    );
    let flag = dropped.clone();
    let timeout = Timeout {
        first_byte: Some(Duration::from_secs(60)),
        idle: short,
        ..Default::default()
    };
    let client = connect(
        Options {
            timeout,
            ..Default::default()
        },
        move |_| {
            let response = stalled(": ping\n\n", &flag);
            async move { Ok(response) }
        },
    );
    assert_eq!(
        client.generate(hello()).await.unwrap_err().code(),
        "idle_timeout"
    );
    let client = connect(
        Options {
            timeout: Timeout::total(Duration::from_millis(20)),
            retries: 3,
            ..Default::default()
        },
        pending,
    );
    assert!(matches!(
        client.generate(hello()).await,
        Err(Error::Deadline)
    ));
    let timeout = Timeout {
        idle: Some(Duration::ZERO),
        ..Default::default()
    };
    let options = Options {
        base_url: "https://example.invalid/v1".into(),
        timeout,
        ..Default::default()
    };
    assert!(matches!(
        ai::connect("custom/fixture", options),
        Err(Error::Config(_))
    ));
}

#[tokio::test]
async fn dropping_a_stream_cancels_the_request_and_reports_its_stats() {
    let dropped = Arc::new(AtomicBool::new(false));
    let flag = dropped.clone();
    let client = connect(Options::default(), move |_| {
        let response = stalled(&text_delta("Hi"), &flag);
        async move { Ok(response) }
    });
    let reported = Arc::new(Mutex::new(None));
    let sink = reported.clone();
    let turn = Turn {
        on_stats: Some(Callback::new(move |stats: &Stats| {
            *sink.lock().unwrap() = Some(stats.clone())
        })),
        ..hello()
    };
    let mut stream = client.stream(turn);
    assert_eq!(
        stream.next().await.unwrap().unwrap(),
        StreamEvent::Text("Hi".into())
    );
    assert!(!dropped.load(Ordering::SeqCst));
    drop(stream);
    assert!(
        dropped.load(Ordering::SeqCst),
        "the request outlived its stream"
    );
    let stats = reported
        .lock()
        .unwrap()
        .clone()
        .expect("no stats for the cancelled turn");
    assert!(
        stats.outcome.is_none() && stats.first_text.is_some() && stats.requests == 1,
        "{stats:?}"
    );
}

#[tokio::test]
async fn a_stream_yields_text_then_the_validated_turn() {
    let client = connect(Options::default(), |_| async {
        let item = json!({"type": "response.output_item.done", "item": {"type": "message", "content": [{"type": "output_text", "text": "Preview port 4173"}]}});
        Ok(reply(
            200,
            format!(
                "{}{}data: {item}\n\n{COMPLETED}",
                text_delta("Preview "),
                text_delta("port 4173")
            ),
        ))
    });
    let mut stream = client.stream(hello());
    let (mut text, mut last) = (String::new(), None);
    while let Some(event) = stream.next().await {
        assert!(last.is_none(), "an event followed the reply");
        match event.unwrap() {
            StreamEvent::Text(delta) => text.push_str(&delta),
            StreamEvent::Reply(reply) => last = Some(reply),
        }
    }
    let last = last.unwrap();
    assert_eq!(
        (text.as_str(), last.outcome, last.text.as_str()),
        ("Preview port 4173", Outcome::Text, "Preview port 4173")
    );
}

#[tokio::test]
async fn a_stream_delivers_text_before_a_failure() {
    let client = connect(Options::default(), |_| async {
        Ok(reply(200, text_delta("Hi")))
    });
    let mut stream = client.stream(hello());
    let (mut text, mut failure) = (String::new(), None);
    while let Some(event) = stream.next().await {
        match event {
            Ok(StreamEvent::Text(delta)) => text.push_str(&delta),
            Ok(StreamEvent::Reply(_)) => panic!("a cut stream produced a reply"),
            Err(error) => failure = Some(error),
        }
    }
    assert_eq!(
        (text.as_str(), failure.unwrap().code()),
        ("Hi", "stream_interrupted")
    );
}

#[tokio::test]
async fn retries_never_replay_delivered_text() {
    for interrupted in [false, true] {
        let requests = Arc::new(AtomicUsize::new(0));
        let count = requests.clone();
        let client = connect(
            Options {
                retries: 3,
                ..Default::default()
            },
            move |_| {
                count.fetch_add(1, Ordering::SeqCst);
                // Data that arrives with a failure is still delivered.
                let response = if interrupted {
                    broken(200, &text_delta("Hi"))
                } else {
                    reply(200, text_delta("Hi"))
                };
                async move { Ok(response) }
            },
        );
        let mut stream = client.stream(hello());
        assert_eq!(
            stream.next().await.unwrap().unwrap(),
            StreamEvent::Text("Hi".into())
        );
        assert_eq!(
            stream.next().await.unwrap().unwrap_err().code(),
            "stream_interrupted"
        );
        assert_eq!(requests.load(Ordering::SeqCst), 1);
    }
}

#[tokio::test]
async fn retry_waits_are_bounded() {
    let requests = Arc::new(AtomicUsize::new(0));
    let count = requests.clone();
    let client = connect(
        Options {
            retries: 2,
            ..Default::default()
        },
        move |_| {
            let response = if count.fetch_add(1, Ordering::SeqCst) % 100 < 2 {
                reply(503, "").with_header("retry-after", "0")
            } else {
                reply(200, COMPLETED)
            };
            async move { Ok(response) }
        },
    );
    let waits = Arc::new(Mutex::new(Vec::new()));
    let sink = waits.clone();
    let turn = Turn {
        on_retry: Some(Callback::new(move |event: &RetryEvent| {
            sink.lock().unwrap().push(event.clone())
        })),
        ..hello()
    };
    client.generate(turn).await.unwrap();
    let waits = waits.lock().unwrap().clone();
    assert_eq!(
        (
            requests.load(Ordering::SeqCst),
            waits.len(),
            waits[1].attempt,
            waits[0].status
        ),
        (3, 2, 2, 503)
    );
    // A zero Retry-After still ends at the attempt limit.
    let always = connect(
        Options {
            retries: 2,
            ..Default::default()
        },
        |_| async { Ok(reply(503, "").with_header("retry-after", "0")) },
    );
    let counted = Arc::new(AtomicUsize::new(0));
    let count = counted.clone();
    let turn = Turn {
        on_retry: Some(Callback::new(move |_: &RetryEvent| {
            _ = count.fetch_add(1, Ordering::SeqCst)
        })),
        ..hello()
    };
    assert_eq!(
        (
            always.generate(turn).await.unwrap_err().status(),
            counted.load(Ordering::SeqCst)
        ),
        (503, 2)
    );
    // A wait longer than the budget fails at once instead of sleeping.
    struct Busy(AtomicUsize);
    impl ai::Provider for Busy {
        fn generate(&self, _: Request) -> ai::BoxFuture<'_, Result<Reply, Error>> {
            self.0.fetch_add(1, Ordering::SeqCst);
            let failure = ProviderError {
                message: "busy".into(),
                status: 429,
                code: String::new(),
                detail: None,
                wait: Some(Duration::MAX),
            };
            Box::pin(async move { Err(failure.into()) })
        }
    }
    let busy = Arc::new(Busy(AtomicUsize::new(0)));
    let provider = retry(
        busy.clone(),
        RetryPolicy {
            attempts: 3,
            ..Default::default()
        },
    );
    let outcome = tokio::time::timeout(
        Duration::from_secs(2),
        provider.generate(Request::default()),
    )
    .await;
    assert!(
        matches!(outcome, Ok(Err(Error::Provider(_)))),
        "waited on a delay beyond the budget"
    );
    assert_eq!(busy.0.load(Ordering::SeqCst), 1);
}

#[tokio::test]
async fn a_cut_off_error_body_keeps_its_status_and_wait() {
    let client = connect(Options::default(), |_| async {
        Ok(broken(429, "{\"error\":").with_header("Retry-After", "120"))
    });
    let error = client.generate(hello()).await.unwrap_err();
    let failure = error.provider().unwrap();
    assert_eq!(
        (failure.status, failure.wait),
        (429, Some(Duration::from_secs(120)))
    );
}

#[tokio::test]
async fn a_hosted_provider_needs_a_supplied_key() {
    let options = Options {
        key: Key::supply(|_| async { Ok(" ".to_string()) }),
        transport: transport(|_| async { panic!("request sent") }),
        ..Default::default()
    };
    let error = ai::connect("openai/m", options)
        .unwrap()
        .generate(hello())
        .await
        .unwrap_err();
    assert!(
        matches!(&error, Error::Key(source) if source.to_string().contains("set a key")),
        "{error:?}"
    );
    assert!(ai::connect("openai/m", Options::default()).is_err());
}

#[tokio::test]
async fn a_transport_error_is_not_copied_into_the_message() {
    let client = scripted(Protocol::Chat, |_| async {
        Err("proxy said sk-secret".into())
    });
    let error = client.generate(hello()).await.unwrap_err();
    assert!(
        !format!("{error} {error:?}").contains("secret"),
        "{error:?}"
    );
    assert_eq!(
        error.provider().unwrap().detail.as_deref(),
        Some("proxy said sk-secret")
    );
}

#[tokio::test]
async fn a_long_event_read_byte_by_byte_is_checked_once() {
    let text = "é".repeat(400_000);
    let stream = format!(
        "data: {{\"choices\":[{{\"delta\":{{\"content\":\"{text}\"}},\"finish_reason\":\"stop\"}}]}}\n\ndata: [DONE]\n\n"
    );
    let mut cut = stream.clone().into_bytes();
    let at = cut.iter().position(|byte| *byte == 0xc3).unwrap();
    cut[at + 1] = 0x28;
    for (bytes, valid) in [(stream.into_bytes(), true), (cut, false)] {
        let client = scripted(Protocol::Chat, move |_| {
            let response = reply(200, &bytes);
            async move { Ok(response) }
        });
        let got = tokio::time::timeout(Duration::from_secs(20), client.generate(hello()))
            .await
            .expect("too slow");
        match got {
            Ok(reply) => assert!(valid && reply.text == text),
            Err(error) => assert!(!valid, "{error:?}"),
        }
    }
}

#[tokio::test]
async fn fetch_keeps_the_key_on_its_host() {
    let refuse = transport(|request| async move { panic!("sent to {}", request.url) });
    let endpoint = ai::Endpoint {
        base_url: "https://api.example".into(),
        key: "k".into(),
        transport: refuse.clone(),
        ..Default::default()
    };
    assert!(
        matches!(
            endpoint.fetch(".attacker.example/models", None).await,
            Err(Error::Config(_))
        ),
        "accepted a path without a slash"
    );
    let key = Key::supply(|_| async { panic!("key lookup") });
    let endpoint = ai::Endpoint {
        base_url: "https://".into(),
        key,
        transport: refuse,
        ..Default::default()
    };
    assert!(
        endpoint
            .fetch("//elsewhere.invalid/models", None)
            .await
            .is_err(),
        "the path supplied the host"
    );
    let models = transport(|request| async move {
        assert_eq!(
            (request.url.as_str(), request.header("authorization")),
            ("https://api.example/v1/models", Some("Bearer k"))
        );
        Ok(Response::new(200, "\u{feff}{\"data\":[]}"))
    });
    let endpoint = ai::Endpoint {
        base_url: "https://api.example/v1/".into(),
        key: "k".into(),
        transport: models,
        ..Default::default()
    };
    assert_eq!(
        endpoint.fetch("/models", None).await.unwrap(),
        "{\"data\":[]}"
    );
}

/// A short tool turn in each protocol, as its stream.
fn tool_turns() -> [(Protocol, String); 3] {
    let call = json!({"type": "function_call", "call_id": "c1", "name": "lookup", "arguments": "{\"port\":4173}"});
    let said = json!({"type": "message", "role": "assistant", "content": [{"type": "output_text", "text": "Héllo 👋"}]});
    let responses = [
        json!({"type": "response.output_text.delta", "delta": "Héllo 👋"}),
        json!({"type": "response.completed", "response": {"status": "completed", "output": [said, call], "usage": {"input_tokens": 3, "output_tokens": 2}}}),
    ];
    let function = json!({"name": "lookup", "arguments": "{\"port\":4173}"});
    let chat = [
        json!({"choices": [{"delta": {"content": "Héllo 👋", "tool_calls": [{"index": 0, "id": "c1", "type": "function", "function": function}]}}]}),
        json!({"choices": [{"delta": {}, "finish_reason": "tool_calls"}], "usage": {"prompt_tokens": 3, "completion_tokens": 2}}),
    ];
    let anthropic = [
        json!({"type": "content_block_start", "index": 0, "content_block": {"type": "tool_use", "id": "c1", "name": "lookup", "input": {}}}),
        json!({"type": "content_block_delta", "index": 0, "delta": {"type": "input_json_delta", "partial_json": "{\"port\":4173}"}}),
        json!({"type": "content_block_stop", "index": 0}),
        json!({"type": "message_delta", "delta": {"stop_reason": "tool_use"}, "usage": {"input_tokens": 3, "output_tokens": 2}}),
        json!({"type": "message_stop"}),
    ];
    let wire = |events: &[Value]| {
        events
            .iter()
            .map(|event| format!("data: {event}\n\n"))
            .collect::<String>()
    };
    [
        (Protocol::Responses, wire(&responses)),
        (Protocol::Chat, wire(&chat) + "data: [DONE]\n\n"),
        (Protocol::Anthropic, wire(&anthropic)),
    ]
}

#[tokio::test]
async fn a_damaged_stream_fails_or_is_a_complete_turn() {
    for (protocol, stream) in tool_turns() {
        let whole = scripted(protocol, {
            let stream = stream.clone();
            move |_| {
                let response = reply(200, &stream);
                async move { Ok(response) }
            }
        });
        let intact = whole.generate(hello()).await.unwrap();
        assert_eq!(
            (intact.outcome, intact.calls.len()),
            (Outcome::Tools, 1),
            "{protocol:?}"
        );
        for seed in 1..=400u64 {
            // A small generator, so a failing seed reproduces.
            let mut state = seed.wrapping_mul(0x9e37_79b9_7f4a_7c15) | 1;
            let mut next = move |below: usize| {
                state ^= state << 13;
                state ^= state >> 7;
                state ^= state << 17;
                (state % below as u64) as usize
            };
            let mut bytes = stream.clone().into_bytes();
            for _ in 0..=next(3) {
                let at = next(bytes.len());
                match next(4) {
                    0 => bytes[at] = next(256) as u8,
                    1 => drop(bytes.remove(at)),
                    2 => bytes.insert(at, next(256) as u8),
                    _ => bytes.truncate(at),
                }
                if bytes.is_empty() {
                    break;
                }
            }
            let client = scripted(protocol, move |_| {
                let response = Response::new(200, bytes.clone());
                async move { Ok(response) }
            });
            let got = tokio::time::timeout(Duration::from_secs(5), client.generate(hello())).await;
            let Ok(turn) =
                got.unwrap_or_else(|_| panic!("{protocol:?} seed {seed} never finished"))
            else {
                continue;
            };
            // Whatever survived the damage must still be a turn an application can act on.
            assert_eq!(
                turn.calls.is_empty(),
                turn.outcome != Outcome::Tools,
                "{protocol:?} seed {seed}"
            );
            for call in &turn.calls {
                let arguments = serde_json::from_str::<Value>(&call.arguments);
                assert!(
                    !call.name.is_empty() && arguments.is_ok_and(|value| value.is_object()),
                    "{protocol:?} seed {seed}: {call:?}"
                );
            }
        }
    }
}

#[tokio::test]
async fn a_request_does_not_print_its_key_or_prompt() {
    let printed = Arc::new(Mutex::new(String::new()));
    let seen = printed.clone();
    let client = connect(
        Options {
            key: "sk-secret".into(),
            retries: u32::MAX,
            ..Default::default()
        },
        move |request| {
            *seen.lock().unwrap() = format!("{request:?}");
            async { Ok(reply(200, COMPLETED)) }
        },
    );
    client.generate(hello()).await.unwrap();
    let printed = printed.lock().unwrap();
    assert!(printed.contains("authorization") && printed.contains("example.invalid"));
    assert!(
        !printed.contains("sk-secret") && !printed.contains("Hello"),
        "{printed}"
    );
}

#[tokio::test]
async fn a_limit_too_long_to_count_sets_no_deadline() {
    let forever = Some(Duration::MAX);
    let client = connect(
        Options {
            timeout: Timeout {
                total: forever,
                first_byte: forever,
                idle: forever,
            },
            ..Default::default()
        },
        |_| async { Ok(reply(200, COMPLETED)) },
    );
    assert_eq!(
        client.generate(hello()).await.unwrap().outcome,
        Outcome::Text
    );
}
