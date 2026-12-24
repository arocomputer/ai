# What is Ai?

Ai is a toolkit for building AI-powered software, in TypeScript, Go and Rust. Use it
to stream text, let a model call your code or turn an answer into a value your
app can check. The same code works with OpenAI, Anthropic, other providers and
servers on your own machine.

## Choose a starting point

| What you want | Where to go |
| --- | --- |
| Try it without an API key | [Run it offline](first.md#run-it-offline) |
| Add it to a project | [Install Ai](install.md), then [stream a live reply](first.md#stream-a-live-reply) |
| Use a model on your machine | [Connect a local server](providers.md#local-servers) |
| Use a subscription | [Check which accounts your app can use](accounts.md) |
| Build on a working client | [Ask a follow-up](usage.md), [call a tool](tools.md) or [validate JSON](structured.md) |
| Fix a failed request | [Find the cause](errors.md) from the outcome or error code |

## TypeScript, Go or Rust

The clients send the same requests and read replies the same way. Each guide
shows all three. They have their own version numbers and release separately.

| | TypeScript | Go | Rust |
| --- | --- | --- | --- |
| Import | `@arocomputer/ai` | `aro.computer/ai` | `ai`, from the crate `aroai` |
| Runs on | Bun and Node.js 24+ | Go 1.27+ | Rust 1.85+ with Tokio |
| Needs | No other packages | Only the standard library | `reqwest`, `serde` and `tokio` |
| Names | `maxTokens` | `MaxTokens` | `max_tokens` |
| Failures | Throws an error | Returns an `error` | Returns a `Result` |
| Cancel a request | `signal` | The context | Drop the future |
| Durations | Milliseconds | `time.Duration` | `std::time::Duration` |
| Unknown values | Absent | `nil` | `None` |

The text uses the TypeScript names. In Go, capitalize them. In Rust, write them
in snake case. The client reference lists the ones that differ
[in Go](reference.md#names-in-go) and [in Rust](reference.md#names-in-rust).

## What is a turn?

A turn is one request to the model and its one reply. You send the whole
conversation each time, and Ai translates it for the provider, reads the stream
and checks the response.

A model can also ask your app for something before it answers. That takes two
turns. In the first, the model asks for a tool by name. Your app decides whether
to run it and sends back the result in the second.

Ai never runs a tool, stores a conversation or decides to continue. Your app
does. One client can serve many conversations at once.
