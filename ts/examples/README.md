# Build with Ai

[Compare model costs](#compare-model-costs) without a key or model server.
To build an app with a local model, try [chat](#chat-with-memory),
[order lookup](#look-up-an-order) or [ticket routing](#route-a-support-ticket).

These are TypeScript. Go has [runnable examples](../../go/example_test.go) of its own,
and [every guide](../../docs/README.md) has a Go and a Rust sample.

From the repository root, build Ai once. Use Bun, or replace `bun` with
`node` 24 or newer when you run a script.

```sh
./x setup
./x build
```

## Compare model costs

[models.ts](models.ts) finds models with tool support and room for
16,000 input and 1,000 output tokens. It ranks up to five by estimated
cost for 1,000 such turns and counts unpriced matches separately.

```sh
bun ts/examples/models.ts openai
bun ts/examples/models.ts google ./models.json
```

The first command downloads public metadata from models.dev without
sending a prompt. The second reads your own saved copy of
[api.json](https://models.dev/api.json). Provider access, cache discounts
and plan credits can change the actual bill.

## Run a local model

In the next three examples, [local.ts](local.ts) connects to the generic
Chat Completions route on `127.0.0.1`. Start your server, choose an
installed model and set the port. If you used the server command in the
[llama.cpp guide](../../docs/providers.md#local-servers), set `MODEL=local`
and `AI_PORT=8080`.
For Ollama, use the name of a locally installed model and its default port.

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
printf 'My project is called Juniper.\nWhat is my project called?\n' | bun ts/examples/chat.ts
```

## Look up an order

[orders.ts](orders.ts) offers a single read-only tool. The app checks
the requested ID against a sample customer's records before returning a
result to the model. It displays the actual record and asks the model for
a follow-up question from a list appropriate for shipment or pickup.
Choose a model that supports named tool calls and JSON Schema.

```sh
bun ts/examples/orders.ts A102
bun ts/examples/orders.ts A103
```

Try `B404` to see the app refuse another sample customer's order. A missing tool
call or an unexpected ID also stops the exchange.

## Route a support ticket

[triage.ts](triage.ts) requests a queue and a quote using JSON Schema.
The app verifies that the queue exists and the quote appears in the
original ticket. Use a model and server with structured output support.

```sh
printf 'I was charged twice for my subscription.' | bun ts/examples/triage.ts
```

One possible suggestion is `{"queue":"billing","quote":"charged twice"}`.
The script prints a suggestion and never changes a ticket.

## Connect an account

- [plans.ts](plans.ts) reads OpenCode Go usage with `OPENCODE_API_KEY`.
  Run `bun ts/examples/plans.ts` to see remaining percentages and reset times.
  To use Diffuse's saved accounts on Linux or macOS, run
  `node ts/examples/plans.ts --auth-file "$HOME/.diffuse/auth.json"`.
  It selects only `opencode-go`. For a file with just one key, pass
  `--key-file /absolute/path`. Keep both files private with mode `0600`.
  An explicit file takes precedence over the environment. [key.ts](key.ts)
  supplies the key on demand and rereads it once on a 401. Pass the same
  function to `connect` to use it for Go turns. The example exits with code
  2 if any window is rate-limited.
- [openrouter.ts](openrouter.ts) starts an interactive PKCE exchange.
  Set `MODEL` to an OpenRouter model ID and run
  `bun ts/examples/openrouter.ts "What is a merge base?"` for one billable
  streaming request. The key stays in memory. Revoke it after the demo.

See [account access](../../docs/accounts.md) for billing and credential handling.

For offline protocol examples, see the [package checks](../../consumers/README.md).

## Check model accounting

[provider.ts](provider.ts) sends one coding question and checks the
assembled text and usage against a separate reading of the SSE frames.
It expects one JSON value per data line and fails if usage is missing.
The counts include cached tokens. This check cannot verify a provider invoice.

With a local server supporting the corresponding routes, set `MODEL` and
`AI_PORT`. The default port is 11434. Use a locally installed model for
offline work.

```sh
node ts/examples/provider.ts chat
node ts/examples/provider.ts responses
node ts/examples/provider.ts messages
```

These commands use the generic `custom` provider. For [llama.cpp](../../docs/providers.md#local-servers),
add `--llama` to select its preset on any of the three routes. It defaults
to port 8080 unless you set `AI_PORT`. Check named selection on Responses
with `MODEL=local node ts/examples/provider.ts responses --llama --named`.

Add `--suite` to check streaming, two synthetic port lookups, a follow-up
using both results and a structured JSON answer. The model may request
the tools together or one at a time. The check makes four or five requests
and reports elapsed milliseconds and usage for each. Use `--named` in
place of `--suite` to require each function by name in a separate turn.
Servers can support required calls while rejecting named selection.
The check validates the structured answer. It can't prove that the server
enforced the schema during generation.

Hosted checks are manual, can incur charges and require `--live`. Set
the selected provider's key and model in your environment outside the
repository. Run only the selected command.

| Provider | Key variable | Command |
| --- | --- | --- |
| OpenAI | `OPENAI_API_KEY` | `node ts/examples/provider.ts openai --live` |
| Anthropic | `ANTHROPIC_API_KEY` | `node ts/examples/provider.ts anthropic --live` |
| Gemini | `GEMINI_API_KEY` | `node ts/examples/provider.ts google --live` |
| OpenRouter | `OPENROUTER_API_KEY` | `node ts/examples/provider.ts openrouter --live` |
| OpenCode Go | `OPENCODE_API_KEY` | `node ts/examples/provider.ts opencode-go --live` |

To run the extended checks on a hosted provider, append `--suite` or
`--named` to its command and keep `--live`. Use a model that supports the
requested features. The checks stop at the first failed step.

Never add provider keys to CI, test data or shell commands saved in history.

## Evaluate local models

Start a loopback server with a locally installed model. A local gateway can
still forward requests elsewhere, so verify its upstream settings first.
Run from the repository root with the pinned tools.

```sh
MODEL=local ./x evaluate llama.cpp > results.json
MODEL=other AI_PORT=1234 REPEATS=5 PROTOCOL=chat ./x evaluate custom > other.json
```

The CLI accepts only `llama.cpp`, which defaults to port 8080, and
`custom`, which requires a port. It sends no key. Choose `chat`,
`responses` or `anthropic`.

Each repetition runs the [seven probes](../../docs/evaluate.md) in order
with a 90-second turn timeout and no retries. Choose 1 to 10 repetitions.
The default is 3. Allow up to nine model turns per repetition.
Set `CONTEXT_WORDS` to compare retrieval at different lengths. The default
is 512 words and the maximum is 16,384.

Standard output is JSON. Progress goes to stderr. Any failed or inconclusive
check sets a nonzero exit status. Retain the JSON in either case. Compare
failures separately from errors and record server version, template, model
revision and quantization alongside the run. The process peak RSS includes
the runtime and excludes the model server. See [sample results](results.md).
