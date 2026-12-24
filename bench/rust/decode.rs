//! Decode one short tool turn per protocol, with no network. The TypeScript
//! and Go benchmarks beside this one decode the same bytes, so the numbers
//! compare. Run it with `cargo run --release`.

use std::sync::Arc;
use std::time::Instant;

use ai::http::{Request, Response, Transport};
use ai::{Options, Protocol, Tool, Turn, connect, user};
use serde_json::{Value, json};

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let path = concat!(env!("CARGO_MANIFEST_DIR"), "/../../fixtures/turns.json");
    let cases: Vec<Value> = serde_json::from_str(&std::fs::read_to_string(path)?)?;
    let schema =
        json!({"type": "object", "properties": {"id": {"type": "integer"}}, "required": ["id"]});
    let turn = Turn {
        max_tokens: Some(128),
        tools: vec![Tool::new("lookup", "Look up one item", schema)],
        ..Turn::new([user("Say hello, then look up item 7.")])
    };

    for case in &cases {
        let protocol: Protocol = serde_json::from_value(case["protocol"].clone())?;
        let events = case["events"].as_array().ok_or("events")?;
        let body: String = events
            .iter()
            .map(|event| format!("data: {event}\n\n"))
            .collect();
        let transport: Arc<dyn Transport> = Arc::new(move |_: Request| {
            let response = Response::new(200, body.clone());
            async move { Ok(response) }
        });
        let options = Options {
            key: "fixture".into(),
            base_url: "https://example.invalid/v1".into(),
            protocol: Some(protocol),
            transport: Some(transport),
            ..Default::default()
        };
        let client = connect("custom/fixture", options)?;
        let reply = client.generate(turn.clone()).await?;
        assert_eq!(reply.calls.len(), 1);
        for _ in 0..2_000 {
            client.generate(turn.clone()).await?;
        }
        let turns = 20_000;
        let start = Instant::now();
        for _ in 0..turns {
            client.generate(turn.clone()).await?;
        }
        let micros = start.elapsed().as_secs_f64() * 1e6 / f64::from(turns);
        println!(
            "{:<10} {micros:.1} µs/turn",
            case["protocol"].as_str().unwrap_or_default()
        );
    }
    Ok(())
}
