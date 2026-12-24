# Stream a reply

Use `ai.stream()` to display a reply as it arrives and inspect the
outcome at the end. To try follow-ups and cancellation with a local model, run
the [chat example](../ts/examples/README.md#chat-with-memory).

## Display the text

Save this as `stream.mts`, `main.go` or `src/main.rs` in [your project](install.md).
Set the [OpenAI environment variables](first.md#stream-a-live-reply).
Run `bun stream.mts`, `node stream.mts`, `go run .` or `cargo run`. Each attempt may incur charges.

```ts
import { connect, user } from "@arocomputer/ai"

const ai = connect(`openai/${process.env.MODEL}`, {
  key: process.env.OPENAI_API_KEY!,
  timeout: { total: 30_000, firstByte: 10_000, idle: 5_000 },
  retries: 1,
})

const stream = ai.stream({
  messages: [user("Port 4173 busy. Listening on 4174. Which port do I open?")],
  onRetry: ({ attempt, wait }) => console.error("Retry after attempt", attempt, "in", wait, "ms"),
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
	client, err := ai.Connect("openai/"+os.Getenv("MODEL"), ai.Options{
		Key:     os.Getenv("OPENAI_API_KEY"),
		Timeout: ai.Timeout{Total: 30 * time.Second, FirstByte: 10 * time.Second, Idle: 5 * time.Second},
		Retries: 1,
	})
	if err != nil {
		log.Fatal(err)
	}

	turn := ai.Turn{
		Messages: []ai.Message{ai.User("Port 4173 busy. Listening on 4174. Which port do I open?")},
		OnRetry:  func(e ai.RetryEvent) { log.Println("Retry after attempt", e.Attempt, "in", e.Wait) },
	}
	for event, err := range client.Stream(context.Background(), turn) {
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

use ai::{Callback, Options, Outcome, RetryEvent, StreamEvent, Timeout, Turn, connect, user};

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let model = std::env::var("MODEL")?;
    let options = Options {
        key: std::env::var("OPENAI_API_KEY")?.into(),
        timeout: Timeout {
            total: Some(Duration::from_secs(30)),
            first_byte: Some(Duration::from_secs(10)),
            idle: Some(Duration::from_secs(5)),
        },
        retries: 1,
        ..Default::default()
    };
    let client = connect(&format!("openai/{model}"), options)?;

    let turn = Turn {
        on_retry: Some(Callback::new(|e: &RetryEvent| {
            eprintln!("Retry after attempt {} in {:?}", e.attempt, e.wait)
        })),
        ..Turn::new([user(
            "Port 4173 busy. Listening on 4174. Which port do I open?",
        )])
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

You should see a reply mentioning `4174`. Each step of the loop gives you the text
that arrived since the last one, so a slow consumer can receive several
fragments together.

- **In TypeScript**, the request starts when you call `stream`. `stream.reply`
  resolves to the same reply as `generate()`.
- **In Go**, the request starts with the loop. The last event has a `Reply` and no
  text.
- **In Rust**, the request starts with the first `next()`. The last event is
  `StreamEvent::Reply`.

The reply holds the whole text, so printing it again would duplicate the answer.

## Handle an interruption

Text is provisional. If the loop fails after some text, mark that reply
incomplete. In TypeScript `stream.reply` rejects with the same error, so you only
need to handle it once. In Go the error is the last thing the loop yields, and in Rust the last thing
`next()` returns. After you receive text, Ai never retries that request
automatically.

Once you have the reply, the provider finished the exchange. Check the
[outcome](usage.md#read-the-outcome) before storing the reply or processing
[tool calls](tools.md). A tool-only turn can finish without text.
A refusal or output limit can also end the exchange.

## Stop a stream

Use `break` to cancel a running stream from inside the loop. To cancel
while waiting for text, pass an `AbortController` signal and call `abort()` from
your stop handler. In Go, cancel the context you passed to `Stream`. In Rust, drop the stream.
You can also [set timeouts](limits.md#set-a-deadline).
