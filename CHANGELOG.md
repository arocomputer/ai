# Ai releases

## Unreleased

Ai speaks Go

Ai has a second native client. A Go program now gets the same turn as a
TypeScript one: the same validation before a tool call reaches you, the same
errors, the same limits. Nothing runs beside it and nothing sits under it but
Go's standard library. Both clients run one shared set of fixtures, so a
stream one accepts, the other accepts too. Install it with
`go get aro.computer/ai`. TypeScript didn't sit still either: turns stream
through an async iterator, models can be discovered and probed, and there are
more ways to connect.

### New

- [Use Ai from Go](go/README.md) for Responses, Chat Completions and Anthropic Messages. Connect by provider, renew keys, set deadlines and byte limits, and opt into retries, as in TypeScript.
- [Stream with a Go iterator](go/README.md#stream-parse-and-probe), parse structured answers and typed tool batches, and probe a model from Go.
- [Choose a model in Go](go/README.md#choose-a-model) with the models.dev catalog, cost estimates, token budgets and server discovery.
- [Connect an account in Go](go/README.md#connect-an-account) with OpenCode Go usage, OpenRouter PKCE and ChatGPT plan sign-in.
- [Send ChatGPT sign-in through your own HTTP client](go/README.md#connect-an-account) in Go with `chatgpt.WithHTTPClient`, for example to control proxies.
- [Check provider access in Go](go/README.md#check-a-provider-key) without making a model call.
- [Probe a model](docs/evaluate.md) for streaming, instruction following, structured replies, tool choice, replay, recovery and context recall.
- [Discover served models and plan a token budget](docs/catalog.md) alongside models.dev metadata.
- [Run llama.cpp locally](docs/providers.md#local-servers) with the `llama.cpp` preset. Choose Chat Completions, Responses or Messages and override the API root for your server.
- [Choose tools](docs/tools.md#choose-a-tool) per turn. Require a call, select a named function or disable calls.
- [Stream a reply](docs/stream.md) with an async iterator. Set deadlines and retry limits directly on the client.
- [Parse tool calls](docs/tools.md#parse-a-typed-batch) with typed validators before deciding what can run.
- [Filter models](docs/catalog.md#find-matching-models) by capability and token limits. Inspect cost components and context tiers.
- [Connect accounts](docs/accounts.md) with OpenCode Go keys, Ollama Cloud keys or OpenRouter PKCE. Use Gemini, local Ollama, Azure OpenAI and Amazon Bedrock through compatible endpoints.

### Improved

- Go applications no longer need the Node bridge example. It remains for Rust.
- Read saved `api_key` entries in the plan example and reject endpoint overrides.
- [Check OpenCode Go usage](docs/accounts.md#reuse-a-saved-key) with the same credential function you use for turns. Missing or malformed Go keys fail locally. The plan example can select the Go key from a private multi-provider `auth.json` file.
- Measure request sizes without allocating a second UTF-8 copy of the conversation.
- [Compare model costs, chat locally, look up orders and route tickets](examples/README.md). The scripted examples now live in [the package checks](test/consumer/README.md).
- Follow a preview server example from a [first request](docs/first.md) through tool calls and structured answers.
- [Choose a guide](docs/overview.md#choose-a-starting-point) for your setup, from an offline example to a local server.
- Use the new Ai wordmark. The package name stays `@arocomputer/ai`.

### Fixed

- Ignore an Anthropic `effort` that isn't a known level, such as `constructor`, instead of sending an invalid output budget.
- Reject incomplete or contradictory tool batches before returning calls to the application.
- Reject a completed Responses turn that streamed text but returned none, instead of succeeding with an empty message.
- Stop retrying exhausted quotas. Distinguish context overflow from field-length errors.
- Check that output-only token budgets fit the model's context window.
- Handle premature stream endings consistently across providers. Stop automatic retries after delivering text.
- Stream initial Messages text and reject missing blocks, malformed text and conflicting completion data before exposing tool calls.
- Reject duplicate keys in structured answers before calling the application parser.
- Count CRLF bytes in event limits and use normal backoff for malformed numeric `Retry-After` values.

## v0.1.0 · 2026-12-17

First public [npm release](https://www.npmjs.com/package/@arocomputer/ai/v/0.1.0).

### New

- Stream one turn with Responses, Chat Completions or Anthropic Messages on Node.js and Bun.
- Validate proposed tool calls, distinguish incomplete outcomes and replay provider-specific history.
- Bound request and response sizes, cancel streaming and opt into retries.
- Parse structured results, inspect models.dev capabilities and estimate flat text-token costs.
- Use ChatGPT authorization helpers through the separate `@arocomputer/ai/chatgpt` entry point.
