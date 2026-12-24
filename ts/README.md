<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/arocomputer/ai/dev/.github/brand/light.svg">
    <img src="https://raw.githubusercontent.com/arocomputer/ai/dev/.github/brand/dark.svg" width="96" alt="Ai">
  </picture>
</p>

<p align="center"><strong>The building blocks for AI.</strong></p>

<p align="center">
  <a href="../docs/README.md">Docs</a> ·
  <a href="examples/README.md">Examples</a> ·
  <a href="https://www.npmjs.com/package/@arocomputer/ai">npm</a> ·
  <a href="../go/README.md">Go</a> ·
  <a href="../rust/README.md">Rust</a> ·
  <a href="../CHANGELOG.md">Changelog</a>
</p>


Ai is a toolkit for building AI-powered software in TypeScript. Stream a reply,
let a model request data from your app through tools, or turn an answer into a
value your code can use.

Use the same interface with OpenAI, Anthropic and compatible local servers.
Your app keeps the conversation and decides which tools can run.

**Bun and Node.js 24+** · **Zero runtime dependencies** · **Apache 2.0**

> [!IMPORTANT]
> **Ai is pre-1.0 and its API is still changing.** Any release can include
> breaking changes. Pin an exact version, and read the
> [changelog](../CHANGELOG.md) before you upgrade.

## Get started

```sh
bun add --exact @arocomputer/ai
```

For npm, run `npm install --save-exact @arocomputer/ai`. To try Ai without a key,
[run it offline](../docs/first.md#run-it-offline).

## Stream a reply

A preview server started on a different port. Give the model the log and
stream a short explanation to the developer.

Save this as `preview.mts` and set `MODEL` and `OPENAI_API_KEY` in your
environment. Run `bun preview.mts` or `node preview.mts` to make one billable
request.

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

Text is provisional until `stream.reply` resolves. Aborting the signal cancels
the request.

## Get a typed answer

Your app needs the port itself, not a sentence about it. Pass `parse` a schema. Ai
sends it to the model, checks the answer and gives it a type. Run `bun add zod`
first.

```ts
import { connect, user } from "@arocomputer/ai"
import { z } from "zod"

const ai = connect(`openai/${process.env.MODEL}`, { key: process.env.OPENAI_API_KEY! })

const { value } = await ai.parse({
  messages: [user("Port 4173 in use. Listening at http://localhost:4174")],
  schema: z.object({ port: z.int() }),
})
console.log(value.port)
```

Expect `4174`, as a number.
[ArkType and Valibot](../docs/structured.md#choose-a-validator) work too, and Ai
depends on none of them.

## Build on it

The same code works with Claude, Gemini, OpenRouter, Ollama, llama.cpp, Azure
and Bedrock. [Change the provider](../docs/providers.md) and its key, or
[connect a subscription](../docs/accounts.md).

| What your app needs | Where to start |
| --- | --- |
| A follow-up question with the same context | [Keep a conversation](../docs/usage.md) |
| The actual port when the log is missing | [Give the model a tool](../docs/tools.md) |
| A validated port number for your UI | [Parse a structured answer](../docs/structured.md) |
| Tests that run without a key or network | [Script the model](../docs/testing.md) |
| A model that supports your tools and budget | [Check capabilities and costs](../docs/catalog.md) |
| Evidence from your own server | [Probe a model](../docs/evaluate.md) |
| A deadline, a retry policy and time to first text | [Handle slow or failed requests](../docs/limits.md) |

## Imports

| Import | What it has |
| --- | --- |
| `@arocomputer/ai/test` | [Scripted replies](../docs/testing.md) for your tests |
| `@arocomputer/ai/models` | [The model catalog, costs, token budgets and discovery](../docs/catalog.md) |
| `@arocomputer/ai/protocols` | The three protocol clients and `retry`, to compose your own |
| `@arocomputer/ai/opencode` | [OpenCode Go usage](../docs/accounts.md#use-opencode-go) |
| `@arocomputer/ai/openrouter` | [OpenRouter sign-in](../docs/accounts.md#sign-in-with-openrouter) |
| `@arocomputer/ai/chatgpt` | [ChatGPT sign-in](../docs/chatgpt.md) |

## Examples

[Compare model costs](examples/README.md#compare-model-costs) without an
API key. With a local model, [chat with memory](examples/chat.ts),
[look up an order](examples/orders.ts) or [route support tickets](examples/triage.ts).

## The source

| Folder | What it has |
| --- | --- |
| `index.ts`, `turn.ts` | The package's exports, shared types and errors |
| `client/` | `connect`, streaming, retries, typed tools and probes |
| `protocols/` | Responses, Chat Completions and Anthropic Messages, and turn validation |
| `transport/` | HTTP, server-sent events, JSON, deadlines and byte limits |
| `providers/` | Trusted endpoints and account sign-in |
| `models/` | The catalog, costs, budgets and discovery |
| `schema.ts`, `script.ts` | Validator schemas and the scripted test model |

See the [client reference](../docs/reference.md). To change the client, read
[contributing](../.github/CONTRIBUTING.md).
