# Ai for Rust

Stream a reply, check a model's tool calls or decode its answer into a struct.
Ai's Rust client runs on Tokio, and it behaves like the
[TypeScript](../ts/README.md) and [Go](../go/README.md) clients.

> [!IMPORTANT]
> **Ai is pre-1.0 and its API is still changing.** Any release can include
> breaking changes. Read the [changelog](../CHANGELOG.md) before you upgrade.

## Get started

You need Rust 1.85 or newer. The crate is `aroai` and the library in it is
`ai`, so your code writes `use ai::connect`.

```sh
cargo add aroai
cargo add tokio --features macros,rt-multi-thread
```

Start a [llama.cpp server](../docs/providers.md#local-servers) with the alias
`local`, save this as `src/main.rs` and run `cargo run`. Without a server,
[run it offline](../docs/first.md#run-it-offline).

```rs
use std::io::Write;
use std::time::Duration;

use ai::{Options, StreamEvent, Timeout, Turn, connect, user};

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let options = Options {
        timeout: Timeout::total(Duration::from_secs(60)),
        ..Default::default()
    };
    let client = connect("llama.cpp/local", options)?;

    let turn = Turn {
        max_tokens: Some(256),
        ..Turn::new([user("What is a mutex?")])
    };
    let mut stream = client.stream(turn);
    while let Some(event) = stream.next().await {
        match event? {
            StreamEvent::Text(text) => {
                print!("{text}");
                std::io::stdout().flush()?;
            }
            StreamEvent::Reply(reply) => println!("\nOutcome {}", reply.outcome),
        }
    }
    Ok(())
}
```

Text is provisional until the last event brings the `Reply`. Dropping the stream
cancels the request.

If your project also uses the unrelated `ai` crate, rename this one in
`Cargo.toml` with `preview = { package = "aroai", version = "…" }` and write
`use preview::connect`.

## Guides

[The docs](../docs/README.md) show every example in Rust, Go and TypeScript.

| To do this | Use | Read |
| --- | --- | --- |
| Reach a provider or local server | `ai::connect` | [Connect a provider](../docs/providers.md) |
| Wait for a whole reply | `client.generate` | [Continue a conversation](../docs/usage.md) |
| Let the model call your code | `ai::tool`, `ai::decode` | [Call a tool](../docs/tools.md) |
| Get an answer as a struct | `client.parse` | [Validate JSON](../docs/structured.md) |
| Set deadlines and retries | `Timeout`, `retries` | [Set limits and retries](../docs/limits.md) |
| Read a failure | `ai::Error` | [Troubleshoot a request](../docs/errors.md) |
| Check what a model can do | `client.probe` | [Probe a model](../docs/evaluate.md) |

| Module | What it has |
| --- | --- |
| `ai::testing` | [Scripted replies](../docs/testing.md) for your tests |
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
| `testing` | No | `ai::testing` |
| `openrouter` | No | `ai::providers::openrouter` |
| `chatgpt` | No | `ai::providers::chatgpt` |

Requests go through `reqwest` with rustls. Ai starts no tasks of its own:
dropping a future or a stream cancels its request.

See [every public item](https://docs.rs/aroai/latest/ai/). To change the
client, read [contributing](../CONTRIBUTING.md#work-on-the-rust-client).