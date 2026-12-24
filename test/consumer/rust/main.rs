//! An application outside the crate: one offline tool turn through the public
//! modules, as a consumer would import them. `bun run rust` builds and runs it
//! from a separate crate.

use ai::testing::{Reply, script};
use ai::{
    Call, Choice, Options, Tool, Turn, Usage, connect, credentials, decode, models, providers, user,
};
use serde::Deserialize;
use serde_json::json;

#[derive(Deserialize)]
struct Lookup {
    service: String,
}

#[tokio::main]
async fn main() -> Result<(), ai::Error> {
    let model = script([Reply {
        calls: vec![Call {
            name: "port".into(),
            arguments: r#"{"service":"preview"}"#.into(),
            ..Default::default()
        }],
        usage: Some(Usage {
            input: 12,
            output: 5,
            ..Default::default()
        }),
        ..Default::default()
    }]);
    let options = Options {
        base_url: "https://example.invalid/v1".into(),
        key: "offline".into(),
        transport: model.transport(),
        ..Default::default()
    };
    let client = connect("custom/fixture", options)?;
    let schema = json!({"type": "object", "properties": {"service": {"type": "string"}}, "required": ["service"]});
    let tool = Tool::typed::<Lookup>("port", "Find a service's port", schema);
    let turn = Turn {
        messages: vec![user("Which port is the preview on?")],
        tools: vec![tool.clone()],
        choice: Some(Choice::Named("port".into())),
        ..Default::default()
    };
    let reply = client.generate(turn).await?;
    let calls = decode(&reply.calls, &[tool])?;
    let lookup = calls[0]
        .args::<Lookup>()
        .expect("the port tool decodes a lookup");
    // The other public modules must import from outside the crate too.
    let _ = (
        providers::chatgpt::USAGE_PAGE,
        credentials::VerifyError::Rejected,
        models::SOURCE,
    );
    let _ = (providers::opencode::usage, providers::openrouter::begin);
    println!(
        "{} {} {} {}",
        reply.outcome,
        calls[0].call.name,
        lookup.service,
        reply.usage.map_or(0, |usage| usage.input)
    );
    Ok(())
}
