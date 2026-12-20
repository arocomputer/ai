<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/brand/light.svg">
    <img src=".github/brand/dark.svg" width="96" alt="Ai">
  </picture>
</p>

<p align="center"><strong>The building blocks for AI.</strong></p>

<p align="center">
  <a href="docs/README.md">Docs</a> ·
  <a href="examples/README.md">Examples</a> ·
  <a href="https://www.npmjs.com/package/@arocomputer/ai">npm</a> ·
  <a href="go/README.md">Go</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

Ai is a toolkit for building AI-powered software, in TypeScript and Go.
Stream a reply, let a model request data from your app through tools, or turn
an answer into a value your code can use.

Use the same interface with OpenAI, Anthropic and compatible local servers.
Your app keeps the conversation and decides which tools can run.

**Bun, Node.js 24+ and Go 1.27+** · **Zero runtime dependencies** · **Apache 2.0**

> [!IMPORTANT]
> **Ai is pre-1.0 and its API is still changing.** Any release can include
> breaking changes. Pin an exact version, and read the
> [changelog](CHANGELOG.md) before you upgrade.

## Get started

```sh
bun add @arocomputer/ai
```

For npm, run `npm install @arocomputer/ai`. For Go, run
`go get aro.computer/ai` and follow the [Go guide](go/README.md).
The examples below use TypeScript. To try Ai without a key,
[run the offline example](docs/first.md#run-the-example).

## Stream a reply

A preview server started on a different port. Give the model the log and
stream a short explanation to the developer.

Save this as `preview.mts` and set `MODEL` and `OPENAI_API_KEY` in your
environment. Run `bun preview.mts` or `node preview.mts` to make one
billable request.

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

Here's one possible reply.

> Port 4173 was busy, so your preview is running at `http://localhost:4174`.

## In the current source build

[Iterate over replies](docs/stream.md), [validate a batch of tool calls](docs/tools.md#parse-a-typed-batch)
or [filter models by capability and context](docs/catalog.md#find-matching-models).
See [provider setup](docs/providers.md) and [account access](docs/accounts.md)
for Gemini, OpenCode Go, OpenRouter, Ollama, [llama.cpp](docs/providers.md#local-servers), Azure and Bedrock.

## Build on it

Switch [providers](docs/providers.md) with the same `generate` call, or
add the pieces your app needs.

| What your app needs | Where to start |
| --- | --- |
| A follow-up question with the same context | [Keep a conversation](docs/usage.md) |
| The actual port when the log is missing | [Give the model a tool](docs/tools.md) |
| A validated port number for your UI | [Parse a structured answer](docs/structured.md) |
| A model that supports your tools and budget | [Check capabilities and costs](docs/catalog.md) |
| Evidence from your own server | [Probe a model](docs/evaluate.md) |
| A deadline, a retry policy and time to first text | [Handle slow or failed requests](docs/limits.md) |

## Examples

[Compare model costs](examples/README.md#compare-model-costs) without an
API key. With a local model, [chat with memory](examples/chat.ts),
[look up an order](examples/orders.ts) or [route support tickets](examples/triage.ts).

See the [TypeScript reference](docs/reference.md), [native Go client](go/README.md)
and [Rust bridge example](test/consumer/README.md#rust).

## Project

[Roadmap](ROADMAP.md) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) ·
[Brand assets](.github/brand) · [License](LICENSE) · [Notices](NOTICE) ·
[Trademarks](TRADEMARKS.md)
