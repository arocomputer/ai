<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/brand/light.svg">
    <img src=".github/brand/dark.svg" width="96" alt="Ai">
  </picture>
</p>

<p align="center"><strong>The building blocks for AI.</strong></p>

<p align="center">
  <a href="docs/README.md">Docs</a> ·
  <a href="ts/examples/README.md">Examples</a> ·
  <a href="https://www.npmjs.com/package/@arocomputer/ai">npm</a> ·
  <a href="ts/README.md">TypeScript</a> ·
  <a href="go/README.md">Go</a> ·
  <a href="rust/README.md">Rust</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

Ai is a toolkit for building AI-powered software, in TypeScript, Go and Rust.
Stream a reply, let a model request data from your app through tools, or turn
an answer into a value your code can use.

Use the same interface with OpenAI, Anthropic and compatible local servers.
Your app keeps the conversation and decides which tools can run.

**Bun, Node.js 24+, Go 1.27+ and Rust 1.85+** · **Zero runtime dependencies in TypeScript and Go** · **Apache 2.0**

> [!IMPORTANT]
> **Ai is pre-1.0 and its API is still changing.** Any release can include
> breaking changes. Pin an exact version, and read the
> [changelog](CHANGELOG.md) before you upgrade.

## Get started

```sh
bun add --exact @arocomputer/ai
```

```sh
go get aro.computer/ai
```

```sh
cargo add aroai
```

For npm, run `npm install --save-exact @arocomputer/ai`. The Rust crate is `aroai`
and its library is `ai`. To try Ai without a key,
[run it offline](docs/first.md#run-it-offline). [The docs](docs/README.md) show
every example in all three languages.

## Stream a reply

A preview server started on a different port. Give the model the log and
stream a short explanation to the developer.

Save this as `preview.mts`, `main.go` in Go or `src/main.rs` in Rust, and set
`MODEL` and `OPENAI_API_KEY` in your environment. Run `bun preview.mts`,
`node preview.mts`, `go run .` or `cargo run` to make one billable request.

```ts
import { connect, user } from "@arocomputer/ai"

const ai = connect(`openai/${process.env.MODEL}`, { key: process.env.OPENAI_API_KEY! })

const stream = ai.stream({
  instructions: "Explain the log in one sentence. Include the URL.",
  messages: [user("Port 4173 in use. Listening at http://localhost:4174")],
  signal: AbortSignal.timeout(30_000),
})
for await (const text of stream) process.stdout.write(text)

const { outcome } = await stream.reply
if (outcome !== "text") throw new Error(outcome)
```

<details>
<summary>In Go</summary>

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"aro.computer/ai"
)

func main() {
	client, err := ai.Connect("openai/"+os.Getenv("MODEL"), ai.Options{Key: os.Getenv("OPENAI_API_KEY")})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	turn := ai.Turn{
		Instructions: "Explain the log in one sentence. Include the URL.",
		Messages:     []ai.Message{ai.User("Port 4173 in use. Listening at http://localhost:4174")},
	}
	for event, err := range client.Stream(ctx, turn) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Print(event.Text)
		if reply := event.Reply; reply != nil {
			fmt.Println()
			if reply.Outcome != ai.OutcomeText {
				log.Fatal(reply.Outcome)
			}
			if reply.Usage != nil {
				fmt.Printf("%+v\n", *reply.Usage)
			}
		}
	}
}
```

</details>

<details>
<summary>In Rust</summary>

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

</details>

Here's one possible reply.

> Port 4173 was busy, so your preview is running at `http://localhost:4174`.

## Get a typed answer

Your app needs the port itself, not a sentence about it. Pass `parse` a schema. Ai
sends it to the model, checks the answer and gives it a type. In TypeScript, run
`bun add zod` first. In Rust, run `cargo add serde schemars --features serde/derive`.

```ts
import { connect, user } from "@arocomputer/ai"
import { z } from "zod"

const ai = connect(`openai/${process.env.MODEL}`, { key: process.env.OPENAI_API_KEY! })

const { value } = await ai.parse({
  messages: [user("Port 4173 in use. Listening at http://localhost:4174")],
  schema: z.object({ port: z.int() }),
})
console.log(value.port)
```

<details>
<summary>In Go</summary>

```go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"aro.computer/ai"
)

type preview struct {
	Port int `json:"port"`
}

func main() {
	client, err := ai.Connect("openai/"+os.Getenv("MODEL"), ai.Options{Key: os.Getenv("OPENAI_API_KEY")})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	value, _, err := client.Parse(ctx, ai.Turn{
		Messages: []ai.Message{ai.User("Port 4173 in use. Listening at http://localhost:4174")},
	}, ai.JSON[preview]{Schema: json.RawMessage(`{"type":"object","properties":{"port":{"type":"integer"}},"required":["port"],"additionalProperties":false}`)})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(value.Port)
}
```

</details>

<details>
<summary>In Rust</summary>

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

</details>

Expect `4174`, as a number. In TypeScript,
[ArkType and Valibot](docs/structured.md#choose-a-validator) work too, and Ai
depends on none of them.

## Build on it

The same code works with Claude, Gemini, OpenRouter, Ollama, llama.cpp, Azure
and Bedrock. [Change the provider](docs/providers.md) and its key, or
[connect a subscription](docs/accounts.md).

| What your app needs | Where to start |
| --- | --- |
| A follow-up question with the same context | [Keep a conversation](docs/usage.md) |
| The actual port when the log is missing | [Give the model a tool](docs/tools.md) |
| A validated port number for your UI | [Parse a structured answer](docs/structured.md) |
| Tests that run without a key or network | [Script the model](docs/testing.md) |
| A model that supports your tools and budget | [Check capabilities and costs](docs/catalog.md) |
| Evidence from your own server | [Probe a model](docs/evaluate.md) |
| A deadline, a retry policy and time to first text | [Handle slow or failed requests](docs/limits.md) |

## Examples

[Compare model costs](ts/examples/README.md#compare-model-costs) without an
API key. With a local model, [chat with memory](ts/examples/chat.ts),
[look up an order](ts/examples/orders.ts) or [route support tickets](ts/examples/triage.ts).

See the [client reference](docs/reference.md), [Go packages](go/README.md)
and [Rust crate](rust/README.md).

## Project

[Contributing](.github/CONTRIBUTING.md) · [Security](.github/SECURITY.md) ·
[Brand assets](.github/brand) · [License](LICENSE) · [Notices](NOTICE) ·
[Trademarks](TRADEMARKS.md)
