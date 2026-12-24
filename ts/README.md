# Ai for TypeScript

Stream a reply, check a model's tool calls or parse its answer into a typed
value. Ai's TypeScript client runs on Bun and Node.js 24+ and has no runtime
dependencies. The [Go](../go/README.md) and [Rust](../rust/README.md) clients
behave like it.

> [!IMPORTANT]
> **Ai is pre-1.0 and its API is still changing.** Any release can include
> breaking changes. Read the [changelog](../CHANGELOG.md) before you upgrade.

## Get started

```sh
bun add --exact @arocomputer/ai
```

For npm, run `npm install --save-exact @arocomputer/ai`. Then
[stream a reply](../README.md#stream-a-reply), or
[run it offline](../docs/first.md#run-it-offline) without a key.

## Guides

[The docs](../docs/README.md) show every example in TypeScript, Go and Rust.

| To do this | Use | Read |
| --- | --- | --- |
| Reach a provider or local server | `connect` | [Connect a provider](../docs/providers.md) |
| Wait for a whole reply | `client.generate` | [Continue a conversation](../docs/usage.md) |
| Let the model call your code | `tool`, `decode` | [Call a tool](../docs/tools.md) |
| Get an answer as a typed value | `client.parse` | [Validate JSON](../docs/structured.md) |
| Set deadlines and retries | `timeout`, `retries` | [Set limits and retries](../docs/limits.md) |
| Read a failure | `ProviderError` | [Troubleshoot a request](../docs/errors.md) |
| Check what a model can do | `client.probe` | [Probe a model](../docs/evaluate.md) |

| Import | What it has |
| --- | --- |
| `@arocomputer/ai/test` | [Scripted replies](../docs/testing.md) for your tests |
| `@arocomputer/ai/models` | [The model catalog, costs, token budgets and discovery](../docs/catalog.md) |
| `@arocomputer/ai/protocols` | The three protocol clients and `retry`, to compose your own |
| `@arocomputer/ai/opencode` | [OpenCode Go usage](../docs/accounts.md#use-opencode-go) |
| `@arocomputer/ai/openrouter` | [OpenRouter sign-in](../docs/accounts.md#sign-in-with-openrouter) |
| `@arocomputer/ai/chatgpt` | [ChatGPT sign-in](../docs/chatgpt.md) |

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