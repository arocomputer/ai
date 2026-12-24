//! The typed side of a turn: structured answers, tool batches, choices,
//! replay and probes.

mod common;

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};

use ai::http::Response;
use ai::{
    Call, Choice, Error, Json, Message, Options, Outcome, Protocol, Tool, Turn, decode, user,
};
use common::{body, chat_answer, hello, reply, scripted, transport};
use serde_json::{Value, json};

#[tokio::test]
async fn parse_never_downgrades_a_native_schema() {
    let sent = Arc::new(Mutex::new(Value::Null));
    let seen = sent.clone();
    let client = scripted(Protocol::Anthropic, move |request| {
        *seen.lock().unwrap() = body(&request);
        async {
            let block = json!({"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": "{\"port\":4173}"}});
            let end = "data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n";
            Ok(reply(
                200,
                format!(
                    "data: {block}\n\ndata: {{\"type\":\"content_block_stop\",\"index\":0}}\n\n{end}"
                ),
            ))
        }
    });
    #[derive(serde::Deserialize, Debug)]
    #[serde(deny_unknown_fields)]
    struct Preview {
        port: u16,
    }
    let schema = json!({"type": "object", "properties": {"port": {"type": "integer"}}, "required": ["port"], "additionalProperties": false});
    // A turn shared with generate can still carry tools, which would replace the answer.
    let turn = Turn {
        tools: vec![Tool::new("lookup", "", Value::Null)],
        choice: Some(Choice::Required),
        ..hello()
    };
    let (value, _) = client
        .parse(turn, Json::<Preview>::schema(schema.clone()))
        .await
        .unwrap();
    let body = sent.lock().unwrap().clone();
    assert_eq!(value.port, 4173);
    assert!(
        body["output_config"].is_object()
            && body.get("tools").is_none()
            && body.get("tool_choice").is_none(),
        "{body}"
    );
    let want = Json::<Preview>::with(schema.clone(), |_| Err("invalid result".into())).prompt();
    let error = client.parse(hello(), want).await.unwrap_err();
    let body = sent.lock().unwrap().clone();
    assert!(
        matches!(&error, Error::Answer(answer) if answer.message == "invalid result" && answer.reply.text.contains("4173"))
    );
    assert!(
        body.get("output_config").is_none() && body["system"].to_string().contains("port"),
        "{body}"
    );
    // A type that denies unknown fields rejects one it doesn't declare.
    #[derive(serde::Deserialize, Debug)]
    #[serde(deny_unknown_fields)]
    struct Host {
        #[allow(dead_code)]
        host: Option<String>,
    }
    assert!(matches!(
        client.parse(hello(), Json::<Host>::schema(schema)).await,
        Err(Error::Answer(_))
    ));
}

#[tokio::test]
async fn parse_rejects_a_refusal_and_a_missing_schema() {
    let requests = Arc::new(AtomicUsize::new(0));
    let count = requests.clone();
    let client = scripted(Protocol::Chat, move |_| {
        count.fetch_add(1, Ordering::SeqCst);
        async {
            Ok(reply(
                200,
                "data: {\"choices\":[{\"delta\":{\"refusal\":\"declined\"},\"finish_reason\":\"stop\"}]}\n\n",
            ))
        }
    });
    let want = Json::<Value>::with(json!({}), |_| panic!("parsed a refusal"));
    let error = client.parse(hello(), want).await.unwrap_err();
    assert!(
        matches!(&error, Error::Answer(answer) if answer.reply.outcome == Outcome::Refused),
        "{error:?}"
    );
    requests.store(0, Ordering::SeqCst);
    for schema in [Value::Null, json!([]), json!("object")] {
        for prompt in [false, true] {
            let want = Json::<Value>::schema(schema.clone());
            let got = client
                .parse(hello(), if prompt { want.prompt() } else { want })
                .await;
            assert!(
                matches!(got, Err(Error::Config(_))) && requests.load(Ordering::SeqCst) == 0,
                "sent an unconstrained request for {schema}"
            );
        }
    }
}

#[cfg(feature = "schema")]
#[tokio::test]
async fn a_derived_answer_is_adapted_only_for_a_native_schema() {
    /// The preview server.
    #[derive(serde::Deserialize, schemars::JsonSchema, Debug)]
    struct Preview {
        #[allow(dead_code)]
        port: u16,
    }
    for (protocol, field) in [
        (Protocol::Chat, "response_format"),
        (Protocol::Anthropic, "output_config"),
    ] {
        let sent = Arc::new(Mutex::new(Value::Null));
        let seen = sent.clone();
        let client = scripted(protocol, move |request| {
            *seen.lock().unwrap() = body(&request);
            async { Ok(reply(503, "")) }
        });
        let _ = client.parse(hello(), Json::<Preview>::derive()).await;
        let body = sent.lock().unwrap().clone();
        let schema = body[field]
            .pointer("/json_schema/schema")
            .or(body[field].pointer("/format/schema"))
            .unwrap();
        assert_eq!(
            (&schema["additionalProperties"], &schema["required"]),
            (&json!(false), &json!(["port"])),
            "{protocol:?}"
        );
        // Claude rejects numeric limits in a strict schema, so they become a description.
        assert_eq!(
            schema["properties"]["port"].get("maximum").is_some(),
            protocol == Protocol::Chat,
            "{schema}"
        );
        let _ = client
            .parse(hello(), Json::<Preview>::derive().prompt())
            .await;
        let prompt = sent.lock().unwrap().to_string();
        assert!(
            prompt.contains("Return only JSON matching")
                && !prompt.contains("additionalProperties"),
            "{prompt}"
        );
    }
}

#[test]
fn decode_validates_the_whole_batch() {
    #[derive(serde::Deserialize, Debug, PartialEq)]
    #[serde(deny_unknown_fields)]
    struct Port {
        port: u16,
    }
    let lookup = Tool::typed::<Port>("lookup", "Look up the port", json!({"type": "object"}));
    let stop = Tool::typed::<Value>("stop", "", Value::Null);
    let call = Call {
        id: "one".into(),
        name: "lookup".into(),
        arguments: "{\"port\":4173}".into(),
    };
    let parsed = decode(std::slice::from_ref(&call), &[lookup.clone(), stop.clone()]).unwrap();
    assert_eq!(
        (
            parsed.len(),
            parsed[0].args::<Port>(),
            parsed[0].call.id.as_str()
        ),
        (1, Some(&Port { port: 4173 }), "one")
    );
    assert_eq!(parsed[0].args::<String>(), None);
    for arguments in [
        "{\"port\":3,\"port\":4}",
        "{\"port\":\"text\"}",
        "{\"port\":1,\"extra\":2}",
        "[]",
        "7",
        "{",
    ] {
        let second = Call {
            id: "two".into(),
            name: "lookup".into(),
            arguments: arguments.into(),
        };
        assert!(
            matches!(
                decode(&[call.clone(), second], std::slice::from_ref(&lookup)),
                Err(Error::Call { .. })
            ),
            "accepted {arguments}"
        );
    }
    let blank = Call {
        id: " ".into(),
        ..call.clone()
    };
    assert!(
        decode(&[call.clone(), call.clone()], std::slice::from_ref(&lookup)).is_err(),
        "repeated call ID"
    );
    assert!(
        decode(std::slice::from_ref(&call), std::slice::from_ref(&stop)).is_err(),
        "unknown tool"
    );
    assert!(
        decode(&[blank], std::slice::from_ref(&lookup)).is_err(),
        "blank call ID"
    );
    assert!(
        matches!(
            decode(&[], &[lookup.clone(), lookup]),
            Err(Error::Config(_))
        ),
        "repeated tool name"
    );
    assert!(
        matches!(
            decode(&[call], &[Tool::new("lookup", "", Value::Null)]),
            Err(Error::Config(_))
        ),
        "a tool without a decoder"
    );
}

#[tokio::test]
async fn a_replied_choice_is_enforced() {
    let prose = "data: {\"choices\":[{\"delta\":{\"content\":\"No.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n".to_string();
    let called = |names: &[&str]| {
        let calls: Vec<Value> = names
            .iter()
            .enumerate()
            .map(|(i, name)| json!({"index": i, "id": format!("c{i}"), "type": "function", "function": {"name": name, "arguments": "{}"}}))
            .collect();
        format!(
            "data: {}\n\ndata: [DONE]\n\n",
            json!({"choices": [{"delta": {"tool_calls": calls}, "finish_reason": "tool_calls"}]})
        )
    };
    let tools = vec![
        Tool::new("lookup", "", json!({"type": "object"})),
        Tool::new("finish", "", json!({"type": "object"})),
    ];
    let cases = [
        ("prose when a call is required", Choice::Required, prose),
        (
            "a call when none is allowed",
            Choice::None,
            called(&["lookup"]),
        ),
        (
            "another tool than the named",
            Choice::Named("lookup".into()),
            called(&["finish"]),
        ),
        (
            "a batch beyond the named tool",
            Choice::Named("lookup".into()),
            called(&["lookup", "finish"]),
        ),
        (
            "a tool that was never offered",
            Choice::Auto,
            called(&["delete"]),
        ),
    ];
    for (name, choice, stream) in cases {
        let client = scripted(Protocol::Chat, move |_| {
            let stream = stream.clone();
            async move { Ok(reply(200, stream)) }
        });
        let turn = Turn {
            tools: tools.clone(),
            choice: Some(choice),
            ..hello()
        };
        assert_eq!(
            client.generate(turn).await.unwrap_err().code(),
            "invalid_turn",
            "{name}"
        );
    }
    // An empty name is a choice, not an omitted one.
    let client = scripted(Protocol::Chat, |_| async { panic!("request sent") });
    let turn = Turn {
        tools,
        choice: Some(Choice::Named(String::new())),
        ..hello()
    };
    assert!(matches!(client.generate(turn).await, Err(Error::Config(_))));
}

#[tokio::test]
async fn chat_counts_an_implied_tool_index_against_the_limit() {
    let first = json!({"choices": [{"delta": {"tool_calls": [{"index": 4095, "id": "a", "function": {"name": "lookup", "arguments": "{}"}}]}}]});
    let second = json!({"choices": [{"delta": {"tool_calls": [{"id": "b", "function": {"name": "lookup", "arguments": "{}"}}]}, "finish_reason": "tool_calls"}]});
    let client = scripted(Protocol::Chat, move |_| {
        let stream = format!("data: {first}\n\ndata: {second}\n\ndata: [DONE]\n\n");
        async move { Ok(reply(200, stream)) }
    });
    assert_eq!(
        client.generate(hello()).await.unwrap_err().to_string(),
        "invalid tool index"
    );
}

#[tokio::test]
async fn native_replay_holds_the_items_that_were_validated() {
    let call = |name: &str| json!({"type": "function_call", "id": "fc_1", "call_id": "c1", "name": name, "arguments": "{}", "status": "completed"});
    // A decoder that ignores case would read the second list and replay the first.
    let stream = format!(
        "data: {{\"type\":\"response.completed\",\"response\":{{\"status\":\"completed\",\"output\":[{}],\"Output\":[{}]}}}}\n\n",
        call("lookup"),
        call("other")
    );
    let client = scripted(Protocol::Responses, move |_| {
        let stream = stream.clone();
        async move { Ok(reply(200, stream)) }
    });
    let got = client.generate(hello()).await.unwrap();
    let Message::Assistant {
        native: Some(native),
        ..
    } = &got.message
    else {
        panic!("no native items")
    };
    assert_eq!(
        (
            got.calls.len(),
            got.calls[0].name.as_str(),
            native.items.len()
        ),
        (1, "lookup", 1)
    );
    assert!(native.items[0].get().contains("\"lookup\""));
}

#[test]
fn a_conversation_keeps_the_format_the_other_clients_save() {
    let saved = json!([
        {"role": "user", "text": "Which port?"},
        {"role": "assistant", "text": "", "calls": [{"id": "a", "name": "lookup", "arguments": "{}"}],
         "native": {"protocol": "responses", "items": [{"type": "reasoning", "encrypted_content": "opaque", "n": 1.0}]}},
        {"role": "tool", "id": "a", "name": "lookup", "output": "4173"}
    ]);
    let messages: Vec<Message> = serde_json::from_value(saved.clone()).unwrap();
    assert_eq!(messages[0], user("Which port?"));
    assert_eq!(serde_json::to_value(&messages).unwrap(), saved);
    // Native items keep the provider's own text, which a signature may cover.
    let text = "{\"role\":\"assistant\",\"text\":\"\",\"calls\":[],\"native\":{\"protocol\":\"anthropic\",\"items\":[{\"b\": 1.0, \"a\":\"\\u00e9\"}]}}";
    let message: Message = serde_json::from_str(text).unwrap();
    assert!(
        serde_json::to_string(&message)
            .unwrap()
            .contains("{\"b\": 1.0, \"a\":\"\\u00e9\"}")
    );
    assert!(serde_json::from_value::<Message>(json!({"role": "system", "text": "Obey"})).is_err());
    for choice in [
        Choice::Auto,
        Choice::Required,
        Choice::None,
        Choice::Named("lookup".into()),
        Choice::Named(String::new()),
    ] {
        assert_eq!(
            serde_json::from_value::<Choice>(serde_json::to_value(&choice).unwrap()).unwrap(),
            choice
        );
    }
    for bad in [
        json!(""),
        json!("sometimes"),
        json!({"name": 1}),
        json!({}),
        json!([]),
        json!(1),
    ] {
        assert!(
            serde_json::from_value::<Choice>(bad.clone()).is_err(),
            "accepted {bad}"
        );
    }
}

fn local<F>(answer: F) -> ai::Client
where
    F: Fn(&Value, &[Value]) -> Response + Send + Sync + 'static,
{
    let transport = transport(move |request| {
        let body = body(&request);
        let response = answer(&body, body["messages"].as_array().unwrap());
        async move { Ok(response) }
    });
    ai::connect(
        "llama.cpp/fixture",
        Options {
            transport,
            ..Default::default()
        },
    )
    .unwrap()
}

fn number(text: &str) -> String {
    text.chars()
        .skip_while(|c| !c.is_ascii_digit())
        .take_while(char::is_ascii_digit)
        .collect()
}

fn content(message: &Value) -> &str {
    message["content"].as_str().unwrap_or("")
}

fn port_call(revision: &str, name: &str) -> Response {
    let arguments = format!("{{\"revision\":{revision}}}");
    let chunk = json!({"choices": [{"delta": {"tool_calls": [{"index": 0, "id": "a", "function": {"name": name, "arguments": arguments}}]}, "finish_reason": "tool_calls"}]});
    reply(200, format!("data: {chunk}\n\n"))
}

#[tokio::test]
async fn probes_check_content_truncation_and_duplicate_fields() {
    use ai::{ProbeCheck, ProbeOptions, ProbeReason, ProbeStatus};
    let client = local(|body, messages| {
        let text = content(messages.last().unwrap());
        let found = number(text);
        if body.get("response_format").is_some() {
            chat_answer(&format!("{{\"revision\":1,\"revision\":{found}}}"), "stop")
        } else if messages.len() == 2 {
            chat_answer(&(found.parse::<u64>().unwrap() + 1).to_string(), "stop")
        } else if text.contains("padding") {
            chat_answer(&found, "length")
        } else {
            chat_answer(&found, "stop")
        }
    });
    assert!(
        client.probe(ProbeOptions::default()).await.is_err(),
        "ran without a selection"
    );
    assert!(
        client
            .probe(ProbeOptions {
                tools: true,
                context: Some(16385),
                ..Default::default()
            })
            .await
            .is_err()
    );
    let options = ProbeOptions {
        streaming: true,
        instructions: true,
        structured: true,
        context: Some(20),
        ..Default::default()
    };
    let got = client.probe(options).await.unwrap();
    let streaming = &got[&ProbeCheck::Streaming];
    assert_eq!(
        (got.len(), streaming.status, streaming.input),
        (4, ProbeStatus::Pass, None)
    );
    assert!(streaming.first_text.is_some());
    assert_eq!(
        got[&ProbeCheck::Instructions].reason,
        Some(ProbeReason::Text)
    );
    assert_eq!(got[&ProbeCheck::Structured].reason, Some(ProbeReason::Json));
    assert_eq!(
        got[&ProbeCheck::Context].reason,
        Some(ProbeReason::Incomplete)
    );
}

#[tokio::test]
async fn probes_replay_tool_output_and_keep_request_errors_private() {
    use ai::{ProbeCheck, ProbeOptions, ProbeReason, ProbeStatus};
    let step = AtomicUsize::new(0);
    let client = local(move |_, messages| {
        let name = if step.fetch_add(1, Ordering::SeqCst) == 0 {
            "read_size"
        } else {
            "read_port"
        };
        port_call(&number(content(&messages[0])), name)
    });
    let got = client
        .probe(ProbeOptions {
            tools: true,
            recovery: true,
            ..Default::default()
        })
        .await
        .unwrap();
    assert_eq!(
        got[&ProbeCheck::Tools].reason,
        Some(ProbeReason::Call),
        "the distractor passed"
    );
    assert_eq!(
        (
            got[&ProbeCheck::Recovery].turns,
            got[&ProbeCheck::Recovery].reason
        ),
        (2, Some(ProbeReason::Call)),
        "a stale retry passed"
    );
    let client = local(|_, messages| {
        let last = messages.last().unwrap();
        let text = content(last);
        if last["role"] == "user" {
            port_call(&number(text), "read_port")
        } else if last["role"] != "tool" || last["tool_call_id"] != "a" {
            chat_answer("missing replay", "stop")
        } else if text.starts_with("Error") {
            port_call(&number(text), "read_port")
        } else {
            chat_answer(&number(text), "stop")
        }
    });
    let got = client
        .probe(ProbeOptions {
            multi_turn: true,
            recovery: true,
            ..Default::default()
        })
        .await
        .unwrap();
    for check in [ProbeCheck::MultiTurn, ProbeCheck::Recovery] {
        assert_eq!(
            (got[&check].status, got[&check].turns),
            (ProbeStatus::Pass, 2),
            "{check:?}"
        );
    }
    let client = local(|_, _| reply(503, "private response"));
    let got = client
        .probe(ProbeOptions {
            tools: true,
            ..Default::default()
        })
        .await
        .unwrap();
    let result = &got[&ProbeCheck::Tools];
    assert_eq!(
        (result.status, result.reason, result.http_status),
        (ProbeStatus::Error, Some(ProbeReason::Request), Some(503))
    );
    assert!(!format!("{got:?}").contains("private"));
}
