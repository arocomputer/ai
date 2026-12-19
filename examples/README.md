# Build with Ai

Start with [model selection](#compare-model-costs) for a program you can
run without a key or model server. Try [chat](#chat-with-memory),
[order lookup](#look-up-an-order) or [ticket routing](#route-a-support-ticket)
to build an app with a local model.

From the repository root, build the current source once. These examples
use APIs newer than the published 0.1.0. Use Bun or replace `bun` with Node.js 24+
when running a script.

```sh
bun install --frozen-lockfile --ignore-scripts
bun run build
```

## Compare model costs

[models.ts](models.ts) finds models with tool support and room for
16,000 input and 1,000 output tokens. It ranks up to five by estimated
cost for 1,000 such turns and counts unpriced matches separately.

```sh
bun examples/models.ts openai
bun examples/models.ts google ./models.json
```

The first command downloads public metadata from models.dev without
sending a prompt. The second reads your own saved copy of
[api.json](https://models.dev/api.json). Provider access, cache discounts
and plan credits can change the actual bill.

## Run a local model

The next three examples use [local.ts](local.ts) to connect to a Chat
Completions server on `127.0.0.1`. Start your server, choose an installed
model and set its port. For [llama.cpp](../docs/providers.md#local-servers)
with the guide’s server command, use `MODEL=local` and `AI_PORT=8080`.
These examples use the generic Chat Completions route. For Ollama, use
the name of a locally installed model and its default port.

```sh
export MODEL=your-installed-model
export AI_PORT=11434
```

Use a local model when the data must stay on your machine. A server on
your machine can still forward requests to a cloud provider.

## Chat with memory

[chat.ts](chat.ts) streams replies, keeps six completed exchanges and
prints token counts to stderr. Use `/clear` to forget the conversation,
`/quit` to exit, or Ctrl-C to cancel. It also accepts one prompt per line.

```sh
printf 'My project is called Juniper.\nWhat is my project called?\n' | bun examples/chat.ts
```

## Look up an order

[orders.ts](orders.ts) offers a single read-only tool. The app checks
the requested ID against a sample customer's records before returning a
result to the model. It displays the actual record and asks the model for
a follow-up question from a list appropriate for shipment or pickup.
Choose a model that supports named tool calls and JSON Schema.

```sh
bun examples/orders.ts A102
bun examples/orders.ts A103
```

Try `B404` to see the app refuse another sample customer’s order. A missing tool
call or an unexpected ID also stops the exchange.

## Route a support ticket

[triage.ts](triage.ts) requests a queue and a quote using JSON Schema.
The app verifies that the queue exists and the quote appears in the
original ticket. Use a model and server with structured output support.

```sh
printf 'I was charged twice for my subscription.' | bun examples/triage.ts
```

One possible suggestion is `{"queue":"billing","quote":"charged twice"}`.
The script prints a suggestion and never changes a ticket.

## Connect an account

- [plans.ts](plans.ts) reads OpenCode Go usage with `OPENCODE_API_KEY`.
  Run `bun examples/plans.ts` to see remaining percentages and reset times.
  To use Diffuse’s saved accounts on Linux or macOS, run
  `node examples/plans.ts --auth-file "$HOME/.diffuse/auth.json"`.
  It selects only `opencode-go`. For a file with just one key, pass
  `--key-file /absolute/path`. Both files must be private (mode `0600`).
  An explicit file takes precedence over the environment. [key.ts](key.ts)
  supplies the key on demand and rereads it once on a 401. Pass the same
  function to `connect` to use it for Go turns. The example exits with code
  2 if any window is rate-limited.
- [openrouter.ts](openrouter.ts) starts an interactive PKCE exchange.
  Set `MODEL` to an OpenRouter model ID and run
  `bun examples/openrouter.ts "What is a merge base?"` for one billable
  streaming request. The key stays in memory. Revoke it after the demo.

See [account access](../docs/accounts.md) for billing and credential handling.

## Go and Rust

Go has a [native client](../go/README.md) with runnable
[examples](../go/example_test.go). The [Rust caller](../test/consumer/README.md#rust)
runs the TypeScript client through a Node process. For offline protocol
examples, see the [package checks](../test/consumer/README.md).
