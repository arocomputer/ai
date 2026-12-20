# Ai releases

## go/Unreleased

Short names, Claude effort levels and safer errors

### New

- [Test your app without a model](docs/testing.md). `aitest.Script` answers a client offline with the text, tool calls and failures you choose.
- `ai.User` and `ai.Answer` build the messages you send, and `reply.Text` and `reply.Calls` read the ones you get back.

### Improved

- **Breaking:** names are shorter, and you connect with `ai.Connect("openai/gpt-5", ai.Options{Key: key})`. [Update your code](docs/migrate.md). Saved messages still work.
- The catalog, OpenRouter sign-in and OpenCode Go usage have [their own packages](docs/migrate.md#import-by-topic): `models`, `openrouter` and `opencode`.
- `ai.Tool` replaces `ai.TypedTool`, so a turn and `ai.Decode` take the same tools.
- ChatGPT sign-in no longer takes a test origin. `chatgpt.WithHTTPClient` covers it.
- `client.Parse` replaces `ai.Structured`. Ai now needs Go 1.27.
- `reply.Usage` is nil when the provider didn't report it.
- `Connect` rejects a `Namespace` outside Responses, and ChatGPT plans reject `MaxTokens`. Ai used to ignore both.
- Error messages no longer quote the provider. Its explanation, which can repeat your prompt, moved to `Detail`. ChatGPT sign-in errors do the same.
- `Connect` names the valid providers when it doesn't recognize one, and asks for a key when a hosted provider has none.
- Waits between retries vary, so clients that failed together don't all return together.

### Fixed

- [`Effort`](docs/providers.md#set-the-effort-on-claude) works on current Claude models, including `xhigh` and `max`. Ai sent a thinking budget that Claude 4.7 and later reject. Claude models that accept only a budget now reject `Effort`.
- Ai sends `MaxTokens` to Claude exactly as you set it.
- Text that arrives together with a connection failure is kept. Ai used to drop it, and could then repeat the request.
- When Claude sends a tool call's arguments all at once, a repeated argument fails the turn.
- An API root without a host name is rejected before Ai asks for your key.
- OpenAI turns carry their reasoning forward when your `BaseURL` ends in a slash.
- A hosted provider never gets your prompt when `KeyFunc` returns an empty key.

## go/v0.1.1 · 2026-12-20

Ai speaks Go

Ai now has a Go client. Install it with `go get aro.computer/ai`. It needs only
Go's standard library, and it checks every tool call before your code sees it,
as the TypeScript client does.

### New

- [Use Ai from Go](go/README.md) for Responses, Chat Completions and Anthropic Messages. Connect by provider, renew keys, set deadlines and byte limits, and opt into retries. Both clients use the same errors and limits.
- [Stream with a Go iterator](go/README.md#stream-parse-and-probe), parse structured answers and typed tool batches, and probe a model.
- [Choose a model in Go](go/README.md#choose-a-model) with the models.dev catalog, cost estimates, token budgets and server discovery.
- [Connect an account in Go](go/README.md#connect-an-account) with OpenCode Go usage, OpenRouter PKCE and ChatGPT plan sign-in.
- [Send ChatGPT sign-in through your own HTTP client](go/README.md#connect-an-account) in Go with `chatgpt.WithHTTPClient`, for example to control proxies.
- [Check provider access in Go](go/README.md#check-a-provider-key) without making a model call.

### Improved

- Go applications no longer need the Node bridge example. It remains for Rust.

## ts/Unreleased

Short names, Claude effort levels and safer errors

### New

- `parse` and `tool` accept schemas from [Zod, ArkType or Valibot](docs/structured.md#choose-a-validator). One schema tells the model what to send, checks the result and gives it a type. Ai still has no dependencies.
- [Test your app without a model](docs/testing.md). `script` from `@arocomputer/ai/test` answers a client offline with the text, tool calls and failures you choose.
- `user` and `answer` build the messages you send, and `reply.text` and `reply.calls` read the ones you get back.
- A rejected structured answer throws an [`AnswerError`](docs/structured.md#choose-how-to-request-json) that keeps the reply and its token usage.

### Improved

- **Breaking:** names are shorter, and you connect with `connect("openai/gpt-5", { key })`. [Update your code](docs/migrate.md). Saved messages still work.
- The catalog, protocol clients, OpenRouter sign-in and OpenCode Go usage have [their own imports](docs/migrate.md#import-by-topic), such as `@arocomputer/ai/models`.
- [`stream`](docs/stream.md) gives you plain text, and `await stream.reply` the completed reply. It replaces `onText` on a connected client. `onText` remains on the protocol clients.
- ChatGPT sign-in accepts your own `fetch`, for example to control proxies. It replaces the test origin.
- `reply.usage` is absent when the provider didn't report it.
- `connect` rejects a `namespace` outside Responses, and ChatGPT plans reject `maxTokens`. Ai used to ignore both.
- Error messages no longer quote the provider. Its explanation, which can repeat your prompt, moved to `detail`. ChatGPT sign-in does the same in a `SignInError`.
- `connect` names the valid providers when it doesn't recognize one, and asks for a key when you forget it. A missing key used to fail on the first request.
- Waits between retries vary, so clients that failed together don't all return together.

### Fixed

- [`effort`](docs/providers.md#set-the-effort-on-claude) works on current Claude models, including `xhigh` and `max`. Ai sent a thinking budget that Claude 4.7 and later reject. Claude models that accept only a budget now reject `effort`.
- Ai sends `maxTokens` to Claude exactly as you set it.
- When Claude sends a tool call's arguments all at once, a repeated argument fails the turn. Ai used to keep the last value silently.
- An API root without a host name is rejected before Ai asks for your key.
- OpenAI turns carry their reasoning forward when your `baseURL` ends in a slash.
- A hosted provider never gets your prompt when your key function returns an empty key.
- A command-line app no longer exits while [ChatGPT sign-in](docs/chatgpt.md) waits for the browser. Call `close` when you finish.

## ts/v0.1.1 · 2026-12-20

Streaming, model discovery and more ways to connect

### New

- [Probe a model](docs/evaluate.md) for streaming, instruction following, structured replies, tool choice, replay, recovery and context recall.
- [Discover served models and plan a token budget](docs/catalog.md) alongside models.dev metadata.
- [Run llama.cpp locally](docs/providers.md#local-servers) with the `llama.cpp` preset. Choose Chat Completions, Responses or Messages and override the API root for your server.
- [Choose tools](docs/tools.md#choose-a-tool) per turn. Require a call, select a named function or disable calls.
- [Stream a reply](docs/stream.md) with an async iterator. Set deadlines and retry limits on the client.
- [Parse tool calls](docs/tools.md#parse-a-typed-batch) with typed validators before deciding what can run.
- [Filter models](docs/catalog.md#find-matching-models) by capability and token limits. Inspect cost components and context tiers.
- [Connect accounts](docs/accounts.md) with OpenCode Go keys, Ollama Cloud keys or OpenRouter PKCE. Use Gemini, local Ollama, Azure OpenAI and Amazon Bedrock through compatible endpoints.

### Improved

- The plan example reads saved `api_key` entries and rejects endpoint overrides.
- [Check OpenCode Go usage](docs/accounts.md#reuse-a-saved-key) with the same credential function you use for turns. Missing or malformed Go keys fail locally. The plan example can select the Go key from a private multi-provider `auth.json` file.
- Ai measures request sizes without allocating a second UTF-8 copy of the conversation.
- [Compare model costs, chat locally, look up orders and route tickets](examples/README.md). The scripted examples now live in [the package checks](test/consumer/README.md).
- The preview server example covers your [first request](docs/first.md), tool calls and structured answers.
- [Choose a guide](docs/overview.md#choose-a-starting-point) for your setup, including offline examples and local servers.
- Ai has a new wordmark. The package name stays `@arocomputer/ai`.

### Fixed

- Ai ignores unknown Anthropic `effort` levels such as `constructor`. It no longer sends an invalid output budget for them.
- Ai rejects incomplete or contradictory tool batches before your app receives any calls.
- A completed Responses turn now fails if it streamed text but returned none. Before, you got an empty message.
- Retries stop when you exhaust your quota. Ai distinguishes context overflow from field-length errors.
- Ai checks that output-only token budgets fit the model's context window.
- If a stream ends early, Ai handles the failure the same way across providers. Automatic retries stop once you receive text.
- Ai streams the initial text in Messages. It rejects missing blocks, malformed text and conflicting completion data before returning tool calls.
- Structured answers with duplicate keys fail before your parser runs.
- Event limits include CRLF bytes. Ai uses normal backoff for malformed numeric `Retry-After` values.

## ts/v0.1.0 · 2026-12-17

First public [npm release](https://www.npmjs.com/package/@arocomputer/ai/v/0.1.0).

### New

- Stream one turn with Responses, Chat Completions or Anthropic Messages on Node.js and Bun.
- Validate proposed tool calls, distinguish incomplete outcomes and replay provider-specific history.
- Bound request and response sizes, cancel streaming and opt into retries.
- Parse structured results, inspect models.dev capabilities and estimate flat text-token costs.
- Use ChatGPT authorization helpers through the separate `@arocomputer/ai/chatgpt` entry point.
