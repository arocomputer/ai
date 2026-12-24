# Set limits and retries

[Set a deadline](#set-a-deadline) to stop a slow request. [Limit the data](#bound-the-data)
to cap the size of a request or response. If a provider is temporarily
unavailable, [retry the request](#retry-a-transient-failure) before the
user sees any text.

## Set a deadline

Set `timeout` on `connect` to a number of milliseconds for the whole turn, or
limit each phase with `timeout: { total: 30_000, firstByte: 10_000, idle: 5_000 }`.
Use positive integers. In Go, write
`Timeout: ai.Timeout{Total: 30 * time.Second, FirstByte: 10 * time.Second}`.
In Rust, write `timeout: Timeout::total(Duration::from_secs(30))`, or set the
`first_byte` and `idle` fields of `Timeout` as well.
There's no timeout by default.

| Field | Stops the request when |
| --- | --- |
| `total` | The whole turn runs out of time, including key lookup, renewals, retries and waits |
| `firstByte` | The first nonempty body chunk hasn't arrived since the HTTP request started |
| `idle` | No further body bytes arrive after the first chunk |

A heartbeat resets the idle timer. Keep a total deadline when a provider
can keep a connection open without sending an answer. The total deadline
raises `TimeoutError`, `context.DeadlineExceeded` in Go or `Error::Deadline` in Rust. A first-byte or idle
timeout raises `ProviderError` with code `first_byte_timeout` or `idle_timeout`.

Pass `signal: AbortSignal.timeout(30_000)` to `generate` for a 30-second
deadline. To support a Cancel button, pass an `AbortController`'s signal
and call `controller.abort()` when the user cancels. Combine signals with
`AbortSignal.any` when either event should stop the request. In Go, use the
context for both. In Rust, drop the future to cancel, or wrap it in
`tokio::time::timeout`.

Set `maxTokens` to a positive integer to limit the tokens a reply can use.
Chat Completions and Messages send `max_tokens`. On Claude it covers thinking
as well as the answer, so leave room for both. Responses sends `max_output_tokens`.
ChatGPT plans set their own limit, so Ai rejects `maxTokens` there. Enforce hard
spending limits in your application.

## Bound the data

Set `limits` on `connect` in bytes. For example, `limits: { event: 524288 }`
caps a single server-sent event at 512 KiB. In Go, that's
`Limits: ai.Limits{Event: 512 << 10}`, and in Rust
`limits: Limits { event: 512 << 10, ..Default::default() }`. Other limits keep their defaults.

| Key | Default | What it counts |
| --- | --- | --- |
| `request` | 8 MiB | One serialized request body |
| `response` | 16 MiB | Decoded response bodies across a request and its credential renewal |
| `event` | 2 MiB | One server-sent event |
| `error` | 64 KiB | One HTTP error body |

Exceeding a limit raises a non-retryable `ProviderError` with code
`request_limit`, `response_limit`, `event_limit` or `error_limit`.
Reduce the data or review the limit before making another request.

## Retry a transient failure

Retries are off by default. Set `retries: 2` on `connect` for up to three attempts. This applies to `generate`, `stream`
and `parse`. Providers may bill each attempt. Use `onRetry` on the
turn to see the failed attempt number, HTTP status, error code and planned
`wait`. A connection ending before the terminal event raises
`stream_interrupted` across all three protocols.

For control over the retry budget and slow-attempt threshold, wrap a
lower-level provider such as `chat`, `responses` or `anthropic` with
`retry`.

To try this with a [local server](providers.md#local-servers), save the
example as `retry.mts`, `main.go` or `src/main.rs`, set `MODEL` and adjust the URL and key for your
server. Run `bun retry.mts`, `node retry.mts`, `go run .` or `cargo run`. The reply goes to standard
output and each attempt's timing goes to standard error.

```ts
import { user } from "@arocomputer/ai"
import { chat, retry } from "@arocomputer/ai/protocols"

const local = chat({ baseURL: "http://127.0.0.1:11434/v1", key: "" })
const client = retry(local, {
  attempts: 2,
  budget: 10_000,
  slow: 3_000,
})
const reply = await client.generate({
  model: process.env.MODEL!,
  instructions: "",
  tools: [],
  messages: [user("What does port in use mean?")],
  signal: AbortSignal.timeout(12_000),
  onText: (text) => process.stdout.write(text),
  onStats: ({ requests, firstText, elapsed }) => console.error({ requests, firstText, elapsed }),
})
if (reply.outcome !== "text") throw new Error(reply.outcome)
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
	local := ai.Chat(ai.Endpoint{BaseURL: "http://127.0.0.1:11434/v1"})
	client, err := ai.Retry(local, ai.RetryPolicy{
		Attempts: 2,
		Budget:   10 * time.Second,
		Slow:     3 * time.Second,
	})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	reply, err := client.Generate(ctx, ai.Request{
		Model: os.Getenv("MODEL"),
		Turn: ai.Turn{
			Messages: []ai.Message{ai.User("What does port in use mean?")},
			OnStats:  func(s ai.Stats) { log.Println(s.Requests, s.FirstText, s.Elapsed) },
		},
		OnText: func(text string) { fmt.Print(text) },
	})
	if err != nil {
		log.Fatal(err)
	}
	if reply.Outcome != ai.OutcomeText {
		log.Fatal(reply.Outcome)
	}
}
```

```rs
use std::io::Write;
use std::time::Duration;

use ai::protocols::chat;
use ai::{Callback, Endpoint, Outcome, Request, RetryPolicy, Stats, Turn, retry, user};

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let local = chat(Endpoint {
        base_url: "http://127.0.0.1:11434/v1".into(),
        ..Default::default()
    });
    let policy = RetryPolicy {
        attempts: 2,
        budget: Duration::from_secs(10),
        slow: Duration::from_secs(3),
    };
    let client = retry(local, policy);

    let request = Request {
        model: std::env::var("MODEL")?,
        turn: Turn {
            on_stats: Some(Callback::new(|s: &Stats| {
                eprintln!("{} {:?} {:?}", s.requests, s.first_text, s.elapsed)
            })),
            ..Turn::new([user("What does port in use mean?")])
        },
        on_text: Some(Callback::new(|text: &str| {
            print!("{text}");
            let _ = std::io::stdout().flush();
        })),
    };
    let reply = tokio::time::timeout(Duration::from_secs(12), client.generate(request)).await??;
    if reply.outcome != Outcome::Text {
        return Err(reply.outcome.as_str().into());
    }
    Ok(())
}
```

Here `attempts: 2` allows one retry. Ai skips it if the first attempt
took more than three seconds or if the wait would push total elapsed time
past ten seconds. The 12-second abort signal can also stop a request
already in progress.

By default, `retry` allows four attempts, a 60-second retry budget and a
20-second threshold for a slow attempt. If the provider sends a valid
`Retry-After` delay or date, Ai waits that long or stops if the wait
exceeds the remaining budget. Use whole seconds or an HTTP date.
With a missing or malformed header, the wait starts at up to one second and
doubles up to 30 seconds. Ai shortens each of these waits by a random amount,
at most half, so clients that failed together don't all return together. Errors with code `insufficient_quota`,
`billing_hard_limit_reached` or `usage_limit_reached` (a ChatGPT plan that has
run out) stop immediately, even on HTTP 429.

Once your app receives any text, Ai won't replay the request.
[Credential renewal after a 401](providers.md#renew-a-credential) happens
within an attempt. To see a retry without a server, [script a 503](testing.md#choose-the-replies)
before the reply.

## Measure latency

`onStats` receives one record per attempt. A renewal can raise
`requests` to two within a record. Compare `firstText` with `elapsed` to distinguish a slow start from a long answer. A tool-only response
may have no first text time.

On a valid response, `outcome` records how the attempt ended.
When usage is known, `speed` is output tokens divided by the
attempt's elapsed seconds, including startup. Compare requests using the
same timing convention.

The record also includes the bytes `sent` and `received` and the last
`requestId` when available. Keep callbacks synchronous. Treat request IDs
and model names as untrusted provider data and keep prompts, keys and
raw responses out of logs.
