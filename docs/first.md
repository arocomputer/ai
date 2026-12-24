# Get your first reply

[Install Ai](install.md), then run one of these in your project. The first needs
no key. The second asks a real model.

## Run it offline

A scripted model plays back the reply you give it. Save this as `offline.mts`,
`main.go` or `src/main.rs`.

```ts
import { connect, user } from "@arocomputer/ai"
import { script } from "@arocomputer/ai/test"

const ai = connect("openai/test", { key: "test", fetch: script("Hello from a scripted model.") })
const reply = await ai.generate({ messages: [user("Say hello.")] })
console.log(reply.text)
```

```go
package main

import (
	"context"
	"fmt"
	"log"

	"aro.computer/ai"
	"aro.computer/ai/aitest"
)

func main() {
	model := aitest.Script(aitest.Reply{Text: "Hello from a scripted model."})
	client, err := ai.Connect("openai/test", ai.Options{Key: "test", HTTPClient: model.Client()})
	if err != nil {
		log.Fatal(err)
	}
	reply, err := client.Generate(context.Background(), ai.Turn{
		Messages: []ai.Message{ai.User("Say hello.")},
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(reply.Text)
}
```

```rs
use ai::testing::script;
use ai::{Options, Turn, connect, user};

#[tokio::main]
async fn main() -> Result<(), ai::Error> {
    let model = script(["Hello from a scripted model."]);
    let options = Options {
        key: "test".into(),
        transport: model.transport(),
        ..Default::default()
    };
    let client = connect("openai/test", options)?;
    let reply = client.generate(Turn::new([user("Say hello.")])).await?;
    println!("{}", reply.text);
    Ok(())
}
```

Run `bun offline.mts`, `node offline.mts`, `go run .` or `cargo run`. You should see
`Hello from a scripted model.` Only the network is replaced, so this is the same
code path a live request takes. You can [test your whole app](testing.md) this way.

## Stream a live reply

Set `OPENAI_API_KEY` to your API key and `MODEL` to an OpenAI model ID your
account can use. Save this as `preview.mts`, `main.go` or `src/main.rs`. Running it can incur
charges.

```ts
import { connect, user } from "@arocomputer/ai"

const model = process.env.MODEL
const key = process.env.OPENAI_API_KEY
if (!model || !key) throw new Error("Set MODEL and OPENAI_API_KEY")

const ai = connect(`openai/${model}`, { key })
const stream = ai.stream({
  instructions: "Explain the log in one sentence. Include the URL.",
  messages: [user("Port 4173 in use. Listening at http://localhost:4174")],
  signal: AbortSignal.timeout(30_000),
})
for await (const text of stream) process.stdout.write(text)
console.log()

const { outcome, usage } = await stream.reply
if (outcome !== "text") throw new Error(outcome)
if (usage) console.log(usage)
```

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

Run `bun preview.mts`, `node preview.mts`, `go run .` or `cargo run`. Expect something like
"Port 4173 was busy, so your preview is running at `http://localhost:4174`."
The wording and token counts depend on your model. To use Claude instead,
[change the connection](providers.md#openai-and-anthropic).

## Read the result

The loop gives you each new piece of text. The completed reply comes last, from
`stream.reply` in TypeScript and the final event in Go and Rust. Its `text` is the whole
answer, so printing both would show it twice.

A stream can fail after the first words arrive. Use the pieces for display, and
check the [outcome](usage.md#read-the-outcome) before you act on a reply. If you
don't need live text, `generate` waits and returns the same reply.

Next, [ask a follow-up](usage.md), [handle interruptions](stream.md) or
[turn the answer into a value](structured.md).
