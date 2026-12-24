<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/arocomputer/ai/dev/.github/brand/light.svg">
    <img src="https://raw.githubusercontent.com/arocomputer/ai/dev/.github/brand/dark.svg" width="96" alt="Ai">
  </picture>
</p>

<p align="center"><strong>The building blocks for AI.</strong></p>

<p align="center">
  <a href="../docs/README.md">Docs</a> ·
  <a href="https://crates.io/crates/aroai">crates.io</a> ·
  <a href="https://docs.rs/aroai/latest/ai/">docs.rs</a> ·
  <a href="../ts/README.md">TypeScript</a> ·
  <a href="../go/README.md">Go</a> ·
  <a href="../CHANGELOG.md">Changelog</a>
</p>


Ai is a toolkit for building AI-powered software in Rust. Stream a reply, let a
model request data from your app through tools, or decode an answer into a
struct.

Use the same interface with OpenAI, Anthropic and compatible local servers.
Your app keeps the conversation and decides which tools can run.

**Rust 1.85+ on Tokio** · **reqwest with rustls** · **Apache 2.0**

> [!IMPORTANT]
> **Ai is pre-1.0 and its API is still changing.** Any release can include
> breaking changes. Pin an exact version, and read the
> [changelog](../CHANGELOG.md) before you upgrade.

## Get started

```sh
cargo add aroai
cargo add tokio --features macros,rt-multi-thread
```

The crate is `aroai` and the library in it is `ai`, so your code writes
`use ai::connect`. To try Ai without a key,
[run it offline](../docs/first.md#run-it-offline).

If your project also uses the unrelated `ai` crate, rename this one in
`Cargo.toml` with `preview = { package = "aroai", version = "…" }` and write
`use preview::connect`.

## Stream a reply

A preview server started on a different port. Give the model the log and
stream a short explanation to the developer.

Save this as `src/main.rs` and set `MODEL` and `OPENAI_API_KEY` in your
environment. Run `cargo run` to make one billable request.

```rs
use std::io::Write;
use std::time::Duration;

use ai::{Options, Outcome, StreamEvent, Timeout, Turn, connect, user};

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let model = std::env::var("MODEL")?;
    let options = Options {
        key: std::env::var("OPENAI_API_KEY")?.into(),
        timeout: Timeout::total(Duration::from_secs(30)),
        ..Default::default()
    };
    let client = connect(&format!("openai/{model}"), options)?;

    let turn = Turn {
        instructions: "Explain the log in one sentence. Include the URL.".into(),
        ..Turn::new([user("Port 4173 in use. Listening at http://localhost:4174")])
    };
    let mut stream = client.stream(turn);
    while let Some(event) = stream.next().await {
        match event? {
            StreamEvent::Text(text) => {
                print!("{text}");
                std::io::stdout().flush()?;
            }
            StreamEvent::Reply(reply) => {
                println!();
                if reply.outcome != Outcome::Text {
                    return Err(reply.outcome.as_str().into());
                }
                if let Some(usage) = reply.usage {
                    println!("{usage:?}");
                }
            }
        }
    }
    Ok(())
}
```

Here's one possible reply.

> Port 4173 was busy, so your preview is running at `http://localhost:4174`.

Text is provisional until the last event brings the `Reply`. Dropping the stream
cancels the request. Ai starts no tasks of its own.

## Get a typed answer

Your app needs the port itself, not a sentence about it. Pass `parse` your type.
Ai takes the schema from it, sends it to the model, checks the answer and decodes
it. Run `cargo add serde schemars --features serde/derive` first.

```rs
use std::time::Duration;

use ai::{Json, Options, Timeout, Turn, connect, user};
use schemars::JsonSchema;
use serde::Deserialize;

#[derive(Deserialize, JsonSchema)]
struct Preview {
    port: u16,
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let model = std::env::var("MODEL")?;
    let options = Options {
        key: std::env::var("OPENAI_API_KEY")?.into(),
        timeout: Timeout::total(Duration::from_secs(30)),
        ..Default::default()
    };
    let client = connect(&format!("openai/{model}"), options)?;

    let turn = Turn::new([user("Port 4173 in use. Listening at http://localhost:4174")]);
    let (preview, _) = client.parse(turn, Json::<Preview>::derive()).await?;
    println!("{}", preview.port);
    Ok(())
}
```

Expect `4174`, as a number.

## Build on it

The same code works with Claude, Gemini, OpenRouter, Ollama, llama.cpp, Azure
and Bedrock. [Change the provider](../docs/providers.md) and its key, or
[connect a subscription](../docs/accounts.md).

| What your app needs | Where to start |
| --- | --- |
| A follow-up question with the same context | [Keep a conversation](../docs/usage.md) |
| The actual port when the log is missing | [Give the model a tool](../docs/tools.md) |
| A validated port number for your UI | [Parse a structured answer](../docs/structured.md) |
| Tests that run without a key or network | [Script the model](../docs/testing.md) |
| A model that supports your tools and budget | [Check capabilities and costs](../docs/catalog.md) |
| Evidence from your own server | [Probe a model](../docs/evaluate.md) |
| A deadline, a retry policy and time to first text | [Handle slow or failed requests](../docs/limits.md) |

## Modules

| Module | What it has |
| --- | --- |
| `ai::test` | [Scripted replies](../docs/testing.md) for your tests |
| `ai::models` | [The model catalog, costs, token budgets and discovery](../docs/catalog.md) |
| `ai::credentials` | [Key checks](../docs/accounts.md#check-a-key-before-saving-it) that send no prompt |
| `ai::providers::opencode` | [OpenCode Go usage](../docs/accounts.md#use-opencode-go) |
| `ai::providers::openrouter` | [OpenRouter sign-in](../docs/accounts.md#sign-in-with-openrouter) |
| `ai::providers::chatgpt` | [ChatGPT sign-in](../docs/chatgpt.md) |
| `ai::protocols` | The three protocol clients, to compose with `ai::retry` |
| `ai::http` | The `Transport` trait, to replace the HTTP client |

## Features

| Feature | Default | What it adds |
| --- | --- | --- |
| `schema` | Yes | `ai::tool` and `Json::derive`, which take a JSON Schema from your type with `schemars` |
| `test` | No | `ai::test` |
| `openrouter` | No | `ai::providers::openrouter` |
| `chatgpt` | No | `ai::providers::chatgpt` |

Requests go through `reqwest` with rustls. Ai starts no tasks of its own:
dropping a future or a stream cancels its request.

See [every public item](https://docs.rs/aroai/latest/ai/). To change the
client, read [contributing](../.github/CONTRIBUTING.md#work-on-the-rust-client).
