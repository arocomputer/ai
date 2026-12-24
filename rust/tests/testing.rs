//! The scripted model, held to the same fixture as `@arocomputer/ai/test` and `aitest`.
#![cfg(feature = "testing")]

mod common;

use ai::testing::{Reply, script};
use ai::{Call, Options, Outcome, Protocol, Usage};
use common::{hello, load};
use serde_json::Value;

fn step(json: &Value) -> Reply {
    let calls = json
        .get("calls")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let text = |call: &Value, key: &str| {
        call.get(key)
            .and_then(Value::as_str)
            .unwrap_or_default()
            .to_string()
    };
    Reply {
        text: json
            .get("text")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .into(),
        calls: calls
            .iter()
            .map(|call| Call {
                id: text(call, "id"),
                name: text(call, "name"),
                arguments: text(call, "arguments"),
            })
            .collect(),
        usage: json
            .get("usage")
            .map(|usage| serde_json::from_value(usage.clone()).unwrap()),
        outcome: json
            .get("outcome")
            .map(|outcome| serde_json::from_value(outcome.clone()).unwrap()),
        status: json
            .get("status")
            .map(|status| status.as_u64().unwrap() as u16),
    }
}

#[tokio::test]
async fn portable_scripts() {
    for protocol in [Protocol::Responses, Protocol::Chat, Protocol::Anthropic] {
        for row in load("script").as_array().unwrap() {
            let name = format!("{protocol:?}/{}", row["name"].as_str().unwrap());
            let model = script([step(&row["step"])]);
            let options = Options {
                key: "test".into(),
                protocol: Some(protocol),
                transport: model.transport(),
                ..Default::default()
            };
            let got = ai::connect("openai/test", options)
                .unwrap()
                .generate(hello())
                .await;
            let want = &row["expected"];
            if let Some(status) = want.get("status") {
                let error = got.expect_err(&name);
                assert_eq!(
                    (error.status() as u64, error.code()),
                    (status.as_u64().unwrap(), want["code"].as_str().unwrap()),
                    "{name}"
                );
                continue;
            }
            let got = got.unwrap_or_else(|error| panic!("{name}: {error:?}"));
            assert_eq!(
                serde_json::to_value(got.outcome).unwrap(),
                want["outcome"],
                "{name}"
            );
            assert_eq!(got.text, want["text"].as_str().unwrap(), "{name}");
            assert_eq!(
                got.usage,
                serde_json::from_value::<Option<Usage>>(want["usage"].clone()).unwrap(),
                "{name}"
            );
            assert_eq!(
                serde_json::to_value(&got.calls).unwrap(),
                want["calls"],
                "{name}"
            );
        }
    }
}

#[tokio::test]
async fn a_script_plays_in_order_records_requests_and_ends() {
    let model = script([
        Reply {
            status: Some(503),
            ..Default::default()
        },
        "4173".into(),
    ]);
    let options = Options {
        key: "secret".into(),
        retries: 1,
        transport: model.transport(),
        ..Default::default()
    };
    let client = ai::connect("openai/test", options).unwrap();
    let reply = client.generate(hello()).await.unwrap();
    assert_eq!(
        (reply.text.as_str(), reply.outcome),
        ("4173", Outcome::Text)
    );
    let sent = model.requests();
    assert_eq!(
        (sent.len(), &sent[1].body["model"]),
        (2, &Value::from("test"))
    );
    assert!(!format!("{sent:?}").contains("secret"));
    assert_eq!(
        client.generate(hello()).await.unwrap_err().code(),
        "script_ended"
    );
}
