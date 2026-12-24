<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/brand/light.svg">
    <img src=".github/brand/dark.svg" width="96" alt="Ai">
  </picture>
</p>

<p align="center"><strong>The building blocks for AI.</strong></p>

<p align="center">
  <a href="docs/README.md">Docs</a> ·
  <a href="ts/README.md">TypeScript</a> ·
  <a href="go/README.md">Go</a> ·
  <a href="rust/README.md">Rust</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

Ai is a toolkit for building AI-powered software, in TypeScript, Go and Rust.
Stream a reply, let a model request data from your app through tools, or turn
an answer into a value your code can use.

Use the same interface with OpenAI, Anthropic and compatible local servers.
Your app keeps the conversation and decides which tools can run.

> [!IMPORTANT]
> **Ai is pre-1.0 and its API is still changing.** Any release can include
> breaking changes. Pin an exact version, and read the
> [changelog](CHANGELOG.md) before you upgrade.

## Pick a client

| | Install | Runs on | Depends on |
| --- | --- | --- | --- |
| [TypeScript](ts/README.md) | `bun add --exact @arocomputer/ai` | Bun and Node.js 24+ | Nothing |
| [Go](go/README.md) | `go get aro.computer/ai` | Go 1.27+ | The standard library |
| [Rust](rust/README.md) | `cargo add aroai` | Rust 1.85+ on Tokio | Tokio, reqwest and serde |

Each client's page has the same two examples in its language. To try Ai without
a key, [run it offline](docs/first.md#run-it-offline).

## What it looks like

A preview server started on a different port. Give the model the log and
stream a short explanation to the developer. This is TypeScript.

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

> Port 4173 was busy, so your preview is running at `http://localhost:4174`.

## One behavior, three languages

The clients send the same requests and read replies the same way. One set of
[fixtures](fixtures/README.md) says what a turn must do, and every client has
to pass it. [The docs](docs/README.md) show every example in all three
languages.

The same code works with Claude, Gemini, OpenRouter, Ollama, llama.cpp, Azure
and Bedrock. [Change the provider](docs/providers.md) and its key, or
[connect a subscription](docs/accounts.md).

## Project

[Contributing](.github/CONTRIBUTING.md) · [Security](.github/SECURITY.md) ·
[Brand assets](.github/brand) · [License](LICENSE) · [Notices](NOTICE) ·
[Trademarks](TRADEMARKS.md)
