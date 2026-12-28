# Ai releases

## rust/Unreleased

Ai for Rust

A native Rust client that does what the TypeScript and Go clients do, on Tokio.
Add the crate `aroai` and write `use ai::connect`.
[Get started](rust/README.md).

### Highlights

- **All three protocols.** Stream a reply, wait for one or parse it into your own type over Responses, Chat Completions and Anthropic Messages.
- **Tools and answers from your types.** `ai::tool` and `Json::derive` take the JSON Schema from a struct, and `decode` checks a whole batch of calls before you run one.
- **Cancel by dropping.** Ai starts no tasks, so dropping a future or a stream stops its request.
- **Tests without a model.** `ai::test::script` plays back the replies, tool calls and failures you write. [Write a test](docs/testing.md).

### New

- `ai::models` loads the models.dev catalog, checks what a model supports, plans a token budget and estimates what a turn costs.
- `ai::credentials::verify` checks a key without sending a prompt.
- `ai::providers` signs in with ChatGPT and OpenRouter and reads OpenCode Go usage.
- `client.probe` measures streaming, tool use and recovery on the model you connect to.
## go/Unreleased

Retries stop when your ChatGPT plan runs out

### Improved

- A short turn decodes about three times faster and allocates a quarter of the memory.
- Parsing a large model catalog is about nine times faster.
- **Breaking:** The scripted model moved from `aro.computer/ai/aitest` to `aro.computer/ai/test`, the name it has in TypeScript and Rust, so change the import and write `test.Script`.

### Fixed

- When a ChatGPT plan runs out, retries stop at once and you get the error. Ai used to keep asking, though the plan doesn't reset for hours or days.

## ts/Unreleased

Retries stop when your ChatGPT plan runs out

### Improved

- Long Claude conversations take less work to send on each turn.
- Long replies decode with about a fifth less work.

### Fixed

- When a ChatGPT plan runs out, retries stop at once and you get the error. Ai used to keep asking, though the plan doesn't reset for hours or days.

## go/v0.1.2 · 2026-12-20

Test your AI app without a model

Write the replies, tool calls and failures you want, and `aitest.Script` sends
them to your code with no key or network. It works with every provider and
protocol, and `model.Requests()` shows what your code sent.
[Write a test](docs/testing.md).

### Highlights

- **Messages take less code.** `ai.User` and `ai.Answer` build the messages you send. `reply.Text` and `reply.Calls` read the ones you get back.
- **Long Claude answers use far less memory.** In our test, reading a 128 KB answer allocates 32 MB in total instead of 1.1 GB.

### Improved

- **Breaking:** you connect with `ai.Connect("openai/gpt-5", ai.Options{Key: key})`, and most names are shorter. Saved conversations still work. [Update your code](docs/migrate.md).
- **Breaking:** Ai now needs Go 1.27. `client.Parse` uses its generic methods and replaces `ai.Structured`.
- The catalog, OpenRouter sign-in and OpenCode Go usage have their own packages: `models`, `openrouter` and `opencode`.
- `ai.Tool` replaces `ai.TypedTool`, so a turn and `ai.Decode` take the same tools.
- An `ai.Error` message is safe to log. The provider's explanation can repeat your prompt, so it's now in `Detail`. ChatGPT sign-in errors do the same.
- `Connect` fails when a hosted provider has no key, and lists the valid providers when you mistype one.
- `reply.Usage` is nil when the provider didn't report it.
- `Connect` rejects a `Namespace` outside Responses, and ChatGPT plans reject `MaxTokens`. Ai used to ignore both.
- When the provider doesn't say how long to wait, retry waits vary, so clients that failed together don't all return together.
- ChatGPT sign-in no longer takes a test origin. Use `chatgpt.WithHTTPClient` instead.

### Fixed

- `Effort` works on current Claude models, including `xhigh` and `max`. Ai used to send a thinking budget, which Claude 4.7 and later reject. Claude models before 4.6 don't accept `Effort`, so leave it out for them. [Set the effort](docs/providers.md#set-the-effort-on-claude).
- Ai sends `MaxTokens` to Claude exactly as you set it. With `Effort`, it used to raise your limit by thousands of tokens.
- You keep text that arrives together with a connection failure. Ai used to drop it, and could then repeat the request.
- Leaving a `Stream` loop early waits for the request to end, so `OnStats` and `OnRetry` never run after the loop.
- A `BaseURL` without a host name, such as `https://:8443/v1`, is rejected before Ai asks for your key.
- A client from `Connect` never sends a hosted provider your prompt when `KeyFunc` returns an empty key.
- A rate limit keeps its `Retry-After` wait when the connection drops partway through the error.
- A system or user message inside a Responses reply can't join your conversation. Ai used to send it back on the next turn.
- When Claude sends a tool call's arguments all at once, a repeated argument fails a completed turn.
- OpenAI models keep their reasoning between turns when your `BaseURL` ends in a slash.

## ts/v0.1.2 · 2026-12-20

Zod in, typed answers out

Hand `parse` a Zod schema and you get back a value that's already checked and
typed. ArkType and Valibot work too, and Ai still has no dependencies.
[Choose a validator](docs/structured.md#choose-a-validator).

### Highlights

- **Test your app without a model.** `script` from `@arocomputer/ai/test` answers your client with the replies, tool calls and failures you write. It needs no key or network. [Write a test](docs/testing.md).
- **Streaming is a plain loop.** `stream` gives you text in a `for await` loop, then the whole reply from `await stream.reply`. It replaces `onText` on a connected client. [Stream a reply](docs/stream.md).
- **Messages take less code.** `user` and `answer` build the messages you send. `reply.text` and `reply.calls` read the ones you get back.

### New

- `tool` takes the same schemas as `parse`. One schema tells the model what to send, checks the result and gives it a type.
- A rejected structured answer throws an `AnswerError`. It keeps the reply, so you can see what the model wrote and the tokens it used.

### Improved

- **Breaking:** you connect with `connect("openai/gpt-5", { key })`, and most names are shorter. Saved conversations still work. A `^0.1.1` range in your `package.json` accepts this version, so pin `0.1.1` if you aren't ready. [Update your code](docs/migrate.md).
- The catalog, protocol clients, OpenRouter sign-in and OpenCode Go usage have their own imports, such as `@arocomputer/ai/models`.
- A `ProviderError` is safe to log. The provider's explanation can repeat your prompt, so it's now in `detail`, and printing the error leaves it out. When OpenAI refuses a ChatGPT sign-in or renewal, a new `SignInError` does the same.
- `connect` throws as soon as you forget the key, and lists the valid providers when you mistype one.
- `reply.usage` is absent when the provider didn't report it. It replaces `usageKnown`.
- `connect` rejects a `namespace` outside Responses, and ChatGPT plans reject `maxTokens`. Ai used to ignore both.
- When the provider doesn't say how long to wait, retry waits vary, so clients that failed together don't all return together.
- ChatGPT sign-in takes your own `fetch`, for example to use a proxy. It replaces `testOrigin`.

### Fixed

- `effort` works on current Claude models, including `xhigh` and `max`. Ai used to send a thinking budget, which Claude 4.7 and later reject. Claude models before 4.6 don't accept `effort`, so leave it out for them. [Set the effort](docs/providers.md#set-the-effort-on-claude).
- Ai sends `maxTokens` to Claude exactly as you set it. With `effort`, it used to raise your limit by thousands of tokens.
- An empty host name in `baseURL` is an error. When `HOST` was empty, `https://${HOST}/v1` used to send your key to a server named `v1`.
- A client from `connect` never sends a hosted provider your prompt when your key function returns an empty key.
- A rate limit keeps its `Retry-After` wait when the connection drops partway through the error.
- A system or user message inside a Responses reply can't join your conversation. Ai used to send it back on the next turn.
- When Claude sends a tool call's arguments all at once, a repeated argument fails a completed turn. Ai used to keep the last value without telling you.
- OpenAI models keep their reasoning between turns when your `baseURL` ends in a slash.
- A command-line app no longer exits while ChatGPT sign-in waits for the browser. Call `close` when you finish.

## go/v0.1.1 · 2026-12-20

Ai speaks Go

Ai now has a Go client. Install it with `go get aro.computer/ai`. It needs only
Go's standard library, and it checks every tool call before your code sees it,
as the TypeScript client does. [Use Ai from Go](go/README.md).

### New

- Connect to Responses, Chat Completions or Anthropic Messages by provider, with the same errors and limits as the TypeScript client.
- Renew keys, set deadlines and byte limits, and opt into retries.
- Stream with a Go iterator, parse structured answers and typed tool batches, and probe a model.
- Choose a model with the models.dev catalog, cost estimates, token budgets and server discovery.
- Connect an account with OpenCode Go usage, OpenRouter PKCE and ChatGPT plan sign-in.
- Send ChatGPT sign-in through your own HTTP client with `chatgpt.WithHTTPClient`, for example to control proxies.
- Check provider access without making a model call.

### Improved

- Go applications no longer need the Node bridge example. It remains for Rust.

## ts/v0.1.1 · 2026-12-20

Streaming, model discovery and more ways to connect

### Highlights

- **Stream a reply.** Read it with an async iterator, and set deadlines and retry limits on the client. [Start streaming](docs/stream.md).
- **Probe a model before you rely on it.** A probe checks streaming, instruction following, structured replies, tool choice, replay, recovery and context recall. [Run a probe](docs/evaluate.md).
- **Connect more accounts.** Use OpenCode Go keys, Ollama Cloud keys or OpenRouter PKCE. Gemini, local Ollama, Azure OpenAI and Amazon Bedrock work through compatible endpoints. [Connect an account](docs/accounts.md).
- **Run llama.cpp locally.** The `llama.cpp` preset takes Chat Completions, Responses or Messages, and you can override the API root for your server. [Set up a local server](docs/providers.md#local-servers).

### New

- Discover served models and plan a token budget alongside models.dev metadata.
- Filter models by capability and token limits, and inspect cost components and context tiers.
- Choose tools per turn: require a call, select a named function or disable calls.
- Parse tool calls with typed validators before deciding what can run.

### Improved

- The plan example reads saved `api_key` entries and rejects endpoint overrides.
- Check OpenCode Go usage with the same credential function you use for turns. Missing or malformed Go keys fail locally. The plan example can select the Go key from a private multi-provider `auth.json` file.
- Ai measures request sizes without allocating a second UTF-8 copy of the conversation.
- The examples compare model costs, chat locally, look up orders and route tickets. The scripted ones now live in the package checks. [See the examples](ts/examples/README.md).
- The preview server example covers your first request, tool calls and structured answers.
- The docs help you choose a guide for your setup, including offline examples and local servers.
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
