# Validate JSON

Turn an answer into a value your code can use. Give `parse` a schema and Ai sends
it to the model, checks the answer and gives you the result with its type. In
TypeScript the schema can come from a library such as Zod. In Go the answer is
decoded into your struct. In Rust the schema comes from your type.

## Extract a port

For TypeScript, run `bun add zod`. Save this as `port.mts`, `main.go` or `src/main.rs` in [your project](install.md). Choose a model with
[native structured output](catalog.md#check-a-model) and set the
[OpenAI environment variables](first.md#stream-a-live-reply). The example
makes one billable request.

```ts
import { connect, user } from "@arocomputer/ai"
import { z } from "zod"

const ai = connect(`openai/${process.env.MODEL}`, { key: process.env.OPENAI_API_KEY! })

const { value, reply } = await ai.parse({
  messages: [user("Find the active port. Port 4173 busy. Listening on 4174.")],
  signal: AbortSignal.timeout(30_000),
  schema: z.object({ port: z.int().min(1).max(65535) }),
})

console.log(value.port)
if (reply.usage) console.log(reply.usage)
```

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

	value, reply, err := client.Parse(ctx, ai.Turn{
		Messages: []ai.Message{ai.User("Find the active port. Port 4173 busy. Listening on 4174.")},
	}, ai.JSON[preview]{Schema: json.RawMessage(`{"type":"object","properties":{"port":{"type":"integer"}},"required":["port"],"additionalProperties":false}`)})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(value.Port)
	if reply.Usage != nil {
		fmt.Printf("%+v\n", *reply.Usage)
	}
}
```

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

    let turn = Turn::new([user(
        "Find the active port. Port 4173 busy. Listening on 4174.",
    )]);
    let (preview, reply) = client.parse(turn, Json::<Preview>::derive()).await?;
    println!("{}", preview.port);
    if let Some(usage) = reply.usage {
        println!("{usage:?}");
    }
    Ok(())
}
```

Run `bun port.mts`, `node port.mts`, `go run .` or `cargo run`. Expect `4174`, followed by token
counts if the provider reports them.

Both reject `{"port":"4174"}`, and the Zod schema also rejects `{"port":70000}`.
In Go, [add your own check](#check-the-value-yourself) for ranges. In Rust, the
type rejects `70000` because the port is a `u16`. A valid number
can still be the wrong port. Confirm it belongs to the user's project
before connecting to it.

## Choose a validator

This applies to TypeScript. Ai works with any library that supports [Standard JSON Schema](https://standardschema.dev/json-schema)
and depends on none of them. Current versions of Zod and ArkType work as they
are. For Valibot, wrap the schema with `toStandardJsonSchema` from
`@valibot/to-json-schema`.

Providers accept only part of JSON Schema:

- **OpenAI requires every field.** Use `.nullable()` instead of `.optional()`.
- **Claude rejects limits such as `minimum` and `maxLength`.** Ai moves them
  into the field's description, and your validator still enforces them.

## Check the value yourself

You can also write the JSON Schema by hand and check the answer in a `parse`
function. Ai sends your schema unchanged, so follow the provider's limits above.
In Go, leave `Parse` out to decode into your type and reject unknown fields.
In Rust, `Json::schema` does the same with serde, and `Json::with` takes your
own check.

```ts
import type { Client } from "@arocomputer/ai"

export async function port(ai: Client, log: string) {
  const { value } = await ai.parse({
    messages: [{ role: "user", text: "Find the active port. " + log }],
    schema: {
      type: "object",
      properties: { port: { type: "integer" } },
      required: ["port"],
      additionalProperties: false,
    },
    parse(answer) {
      if (!answer || typeof answer !== "object" || !("port" in answer) ||
          typeof answer.port !== "number" || !Number.isInteger(answer.port))
        throw new Error("Expected a port")
      return answer.port
    },
  })
  return value
}
```

```go
package preview

import (
	"context"
	"encoding/json"
	"fmt"

	"aro.computer/ai"
)

func Port(ctx context.Context, client *ai.Client, log string) (int, error) {
	port, _, err := client.Parse(ctx, ai.Turn{
		Messages: []ai.Message{ai.User("Find the active port. " + log)},
	}, ai.JSON[int]{
		Schema: json.RawMessage(`{"type":"object","properties":{"port":{"type":"integer"}},"required":["port"],"additionalProperties":false}`),
		Parse: func(answer []byte) (int, error) {
			var value struct{ Port int }
			if err := json.Unmarshal(answer, &value); err != nil {
				return 0, err
			}
			if value.Port < 1 || value.Port > 65535 {
				return 0, fmt.Errorf("port %d is out of range", value.Port)
			}
			return value.Port, nil
		},
	})
	return port, err
}
```

```rs
use ai::{Client, Error, Json, Turn, user};
use serde::Deserialize;
use serde_json::json;

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Preview {
    port: i64,
}

pub async fn port(client: &Client, log: &str) -> Result<u16, Error> {
    let schema = json!({
        "type": "object",
        "properties": {"port": {"type": "integer"}},
        "required": ["port"],
        "additionalProperties": false,
    });
    let want = Json::with(schema, |answer| {
        let preview: Preview = serde_json::from_str(answer)?;
        match u16::try_from(preview.port) {
            Ok(port) if port > 0 => Ok(port),
            _ => Err(format!("port {} is out of range", preview.port).into()),
        }
    });
    let turn = Turn::new([user(format!("Find the active port. {log}"))]);
    let (port, _) = client.parse(turn, want).await?;
    Ok(port)
}
```

## Choose how to request JSON

The default `mode` is `"native"`. Ai requests strict JSON Schema on
Responses and Chat Completions, or `output_config.format` on Anthropic
Messages. Check [model support](catalog.md) first.

For a model that only follows text instructions, set `mode: "prompt"`,
`Prompt: true` in Go or `.prompt()` on the `Json` in Rust.
Ai includes the schema in the instructions. Both modes reject incomplete
turns, tool calls, invalid JSON and duplicate keys before your validator
runs. A rejected answer throws an `AnswerError` whose message names the
fields that failed. Its `reply` still carries the text and its usage. In Go,
`Parse` returns the rejected `Reply` beside the error. In Rust, `Error::Answer`
holds it.

For a second example, [route a support ticket](../ts/examples/triage.ts).
The app checks a proposed queue against a list and verifies the model's
quote against the original ticket.

## Test a failure offline

[Script the model](testing.md) with a reply of `{"port":70000}` and check that
your app handles the error.

Use `generate({ schema, ... })` only if you intend to handle JSON decoding
and validation yourself.
