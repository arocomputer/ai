# Test without a model

Check how your app handles a reply, a tool call or a failure without a key, a
network connection or a bill. Write the replies you need, and `script` plays them
back in order. In Go, it's `aitest.Script`. In Rust, it's `ai::testing::script`, behind the
`testing` feature.

## Script a tool call

This test runs a whole tool exchange. In [your project](install.md), save it as
`port.test.mts` and run `node --test port.test.mts`, save it as `port_test.go`
and run `go test`, or save it as `tests/port.rs` and run `cargo test`.

```ts
import assert from "node:assert/strict"
import { test } from "node:test"
import { answer, connect, user, type Client, type Message } from "@arocomputer/ai"
import { script } from "@arocomputer/ai/test"

// Your app's code takes the client, so a test can pass one with a script.
async function ask(ai: Client, question: string) {
  const tools = [{ name: "preview_port", description: "Read the preview port.", schema: { type: "object" } }]
  const messages: Message[] = [user(question)]
  const first = await ai.generate({ messages, tools })
  if (first.calls.some((call) => call.name !== "preview_port")) throw new Error("Unexpected tool")
  messages.push(first.message, ...first.calls.map((call) => answer(call, "4173")))
  return (await ai.generate({ messages, tools })).text
}

test("the app answers the port lookup", async () => {
  const model = script({ calls: [{ name: "preview_port" }] }, "It's on port 4173.")
  const ai = connect("openai/test", { key: "test", fetch: model })

  assert.equal(await ask(ai, "Which port?"), "It's on port 4173.")
  assert.equal(model.requests.length, 2)
  assert.match(JSON.stringify(model.requests[1]!.body), /4173/)
})
```

```go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"aro.computer/ai"
	"aro.computer/ai/aitest"
)

// Your app's code takes the client, so a test can pass one with a script.
func ask(ctx context.Context, client *ai.Client, question string) (string, error) {
	turn := ai.Turn{
		Messages: []ai.Message{ai.User(question)},
		Tools: []ai.Tool{{
			Name:        "preview_port",
			Description: "Read the preview port.",
			Schema:      json.RawMessage(`{"type":"object"}`),
		}},
	}
	first, err := client.Generate(ctx, turn)
	if err != nil {
		return "", err
	}
	turn.Messages = append(turn.Messages, first.Message)
	for _, call := range first.Calls {
		if call.Name != "preview_port" {
			return "", fmt.Errorf("unexpected tool %s", call.Name)
		}
		turn.Messages = append(turn.Messages, ai.Answer(call, "4173"))
	}
	reply, err := client.Generate(ctx, turn)
	return reply.Text, err
}

func TestPortLookup(t *testing.T) {
	model := aitest.Script(
		aitest.Reply{Calls: []ai.Call{{Name: "preview_port"}}},
		aitest.Reply{Text: "It's on port 4173."},
	)
	client, err := ai.Connect("openai/test", ai.Options{Key: "test", HTTPClient: model.Client()})
	if err != nil {
		t.Fatal(err)
	}

	answer, err := ask(t.Context(), client, "Which port?")
	if err != nil || answer != "It's on port 4173." {
		t.Fatalf("got %q, %v", answer, err)
	}
	if sent := len(model.Requests()); sent != 2 {
		t.Fatalf("sent %d requests, want 2", sent)
	}
}
```

```rs
use ai::testing::{Reply, script};
use ai::{Call, Client, Options, Tool, Turn, answer, connect, user};
use serde_json::json;

// Your app's code takes the client, so a test can pass one with a script.
async fn ask(client: &Client, question: &str) -> Result<String, Box<dyn std::error::Error>> {
    let mut turn = Turn {
        tools: vec![Tool::new(
            "preview_port",
            "Read the preview port.",
            json!({"type": "object"}),
        )],
        ..Turn::new([user(question)])
    };
    let first = client.generate(turn.clone()).await?;
    turn.messages.push(first.message);
    for call in &first.calls {
        if call.name != "preview_port" {
            return Err(format!("unexpected tool {}", call.name).into());
        }
        turn.messages.push(answer(call, "4173"));
    }
    Ok(client.generate(turn).await?.text)
}

#[tokio::test]
async fn port_lookup() {
    let model = script([
        Reply {
            calls: vec![Call {
                name: "preview_port".into(),
                ..Default::default()
            }],
            ..Default::default()
        },
        "It's on port 4173.".into(),
    ]);
    let options = Options {
        key: "test".into(),
        transport: model.transport(),
        ..Default::default()
    };
    let client = connect("openai/test", options).unwrap();

    assert_eq!(
        ask(&client, "Which port?").await.unwrap(),
        "It's on port 4173."
    );
    assert_eq!(model.requests().len(), 2);
}
```

The script replaces only the network. Ai still builds the real request and checks
the reply, for any provider you connect to. A script shows that your app handles
a reply. To find out how a real model behaves, [probe it](evaluate.md).

## Choose the replies

In TypeScript, a string is a complete text reply. Use an object for anything else.
In Go, every reply is an `aitest.Reply` with the same fields, capitalized.
In Rust, a `&str` becomes a text reply with `.into()` and anything else is an
`ai::testing::Reply`.

| Field | What the model does |
| --- | --- |
| `text` | Writes this text |
| `calls` | Calls these tools. `arguments` is an object or JSON text, `{}` by default. Go and Rust take only JSON text. |
| `usage` | Reports `input`, `output` and optional `cached` tokens. Without it, the reply has no usage. |
| `outcome` | Stops early as `"refused"` or `"truncated"` |
| `status` | Fails with this HTTP status. With `retries`, Ai tries a temporary failure such as 503 again at once. |

Your code gets an error with the code `script_ended` if it sends more requests
than you scripted.

## Check what was sent

`model.requests`, `model.Requests()` in Go or `model.requests()` in Rust, lists each request's `url` and `body`, in the provider's own
format. It never holds the key.
