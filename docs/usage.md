# Continue a conversation

Your app answers "Which port do I open?" The user asks "Why did it
change?" Send the original log and answer with the new question. Ai uses
only the messages you include in each request.

## Ask a follow-up

Save this as `chat.mts`, `main.go` or `src/main.rs` in [your project](install.md). Set the
[OpenAI environment variables](first.md#stream-a-live-reply). Both requests
can incur charges.

```ts
import { connect, user, type Message } from "@arocomputer/ai"

const ai = connect(`openai/${process.env.MODEL}`, { key: process.env.OPENAI_API_KEY! })
const messages: Message[] = []

async function ask(text: string) {
  const question = user(text)
  const reply = await ai.generate({
    messages: [...messages, question],
    signal: AbortSignal.timeout(30_000),
  })
  if (reply.outcome !== "text") throw new Error(reply.outcome)
  messages.push(question, reply.message)
  return reply.text
}

console.log(await ask("Port 4173 busy. Listening on 4174. Which port do I open?"))
console.log(await ask("Why did it change?"))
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
	var messages []ai.Message

	ask := func(text string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		question := ai.User(text)
		reply, err := client.Generate(ctx, ai.Turn{Messages: append(messages, question)})
		if err != nil {
			log.Fatal(err)
		}
		if reply.Outcome != ai.OutcomeText {
			log.Fatal(reply.Outcome)
		}
		messages = append(messages, question, reply.Message)
		return reply.Text
	}

	fmt.Println(ask("Port 4173 busy. Listening on 4174. Which port do I open?"))
	fmt.Println(ask("Why did it change?"))
}
```

```rs
use std::time::Duration;

use ai::{Client, Message, Options, Outcome, Timeout, Turn, connect, user};

async fn ask(
    client: &Client,
    messages: &mut Vec<Message>,
    text: &str,
) -> Result<String, Box<dyn std::error::Error>> {
    let question = user(text);
    let mut transcript = messages.clone();
    transcript.push(question.clone());
    let reply = client.generate(Turn::new(transcript)).await?;
    if reply.outcome != Outcome::Text {
        return Err(reply.outcome.as_str().into());
    }
    messages.extend([question, reply.message]);
    Ok(reply.text)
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
    let mut messages = Vec::new();

    println!(
        "{}",
        ask(
            &client,
            &mut messages,
            "Port 4173 busy. Listening on 4174. Which port do I open?"
        )
        .await?
    );
    println!(
        "{}",
        ask(&client, &mut messages, "Why did it change?").await?
    );
    Ok(())
}
```

Run `bun chat.mts`, `node chat.mts`, `go run .` or `cargo run`. The first reply should give port
`4174`. The second should explain that port `4173` was busy.

The example saves only successful exchanges. Use separate histories for
different users. A `session` ID can help a gateway route requests. You
still need to send the messages.

## Read the outcome

Built-in clients report how a turn ended. Use `outcome` to choose the next
step and `stop` for the provider's explanation.

| Outcome | What to do |
| --- | --- |
| `text` | Read `reply.text`. It can be empty. |
| `tools` | Review all proposed calls before [running a tool](tools.md). |
| `refused` | Show the refusal or ask the user to revise their request. |
| `paused` | Decide whether to resume the Anthropic Messages turn. |
| `truncated` | Inspect the stop reason. A shorter prompt or larger output budget may help. |

The last three outcomes are incomplete and expose no calls. A broken
stream, invalid batch or unsupported terminal state is an error instead of a
reply.
If a request fails, [check the outcome or error code](errors.md).

## Preserve the assistant message

Append `reply.message` intact. Even a reply that looks like ordinary text
can include signed or encrypted provider data in `native`. Replay those
items only with their original protocol. When changing providers, start
a fresh history with the context you choose to share.

Long conversations use more input tokens on each request. If you shorten
history, keep a tool call and its results together. Check
[context limits](catalog.md#check-a-model) before sending a long transcript.
