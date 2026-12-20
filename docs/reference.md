# Client reference

Import the client, protocol helpers and types from `@arocomputer/ai`.
To [add ChatGPT sign-in](chatgpt.md), import from `@arocomputer/ai/chatgpt`. See the
[public exports](../ts/index.ts), [client settings](../ts/client/connect.ts)
and [turn types](../ts/turn.ts) for the TypeScript definitions.

## connect

`connect(settings)` returns a stateless client with `complete`, `stream`,
`structured` and `probe` methods. Creating a client makes no request.

| Setting | Meaning |
| --- | --- |
| `provider` | [Provider preset](providers.md) or `custom` |
| `model` | Required provider model ID |
| `apiKey` | String or async function receiving a renewal flag. Use `""` for your own server without authentication. Hosted providers need a key. |
| `baseURL` | Trusted API root, required for custom servers, Azure and Bedrock |
| `protocol` | `responses`, `chat` or `anthropic` override for custom, llama.cpp, OpenAI, Anthropic and OpenCode Go routes |
| `namespace` | Tool namespace for Responses, required for `chatgpt` |
| `limits` | Optional [byte limits](limits.md#bound-the-data) |
| `fetch` | Optional transport taking a URL and `RequestInit` and returning a promise of a web Response |
| `userAgent` | Application identity, required by OpenCode Go |
| `retries` | Additional attempts after transient failures, default zero |
| `timeout` | Total turn deadline in milliseconds |
| `firstByteTimeout` | HTTP request through first body bytes in milliseconds |
| `idleTimeout` | Maximum gap between body chunks in milliseconds |

## probe

`client.probe(options)` [checks selected behaviors](evaluate.md) on the
connected model using synthetic messages. Every selected check sends
requests. Pass `signal` for cancellation and `session` when your provider
requires one. The result has an entry for each selected check. See
`ProbeOptions`, `ProbeCheck` and `ProbeResult` in the current source build.

## stream

`ai.stream(input)` takes the same fields as `complete` except `onText`.
Iterate over `StreamEvent` values with `for await`. Check `event.type`
for `text` with `event.text` or `done` with `event.response`. The iterator
throws on failure. See [Stream a reply](stream.md).

## complete

`await ai.complete(input)` returns one `Response`. Supply `messages` on
every turn. All other fields below are optional.

| Field | Meaning |
| --- | --- |
| `messages` | Ordered [conversation](usage.md) of user, assistant and tool messages |
| `instructions` | Instructions for this request, empty by default |
| `tools` | List of tool names, descriptions and parameter schemas, empty by default |
| `toolChoice` | [Allow, require or disable tools](tools.md#choose-a-tool) or select one by name |
| `onText` | Synchronous callback for each provisional text fragment |
| `onRetry` | Synchronous callback with `attempt`, `status`, `code` and `delayMs` |
| `onDiagnostics` | Synchronous callback for [attempt metrics](limits.md#measure-latency) |
| `signal` | Abort signal for cancellation or a deadline |
| `maxOutput` | Requested maximum output tokens |
| `effort` | Reasoning level, passed to the provider unchanged. [Claude models before Opus 4.6](providers.md#set-the-effort-on-claude) don't accept one |
| `session` | Conversation ID for gateway routing or caching |
| `schema`, `strictSchema` | Request a schema and optionally require native support. The caller validates the response. |

## Messages

| Role | Fields |
| --- | --- |
| `user` | `text` |
| `assistant` | `text`, `calls` and optional protocol-specific `native` items |
| `tool` | Matching `id`, `name` and string `output` |

A `ToolSpec` has a `name`, `description` and JSON Schema `parameters`.
A proposed `Call` has an `id`, `name` and `arguments` containing the
original JSON text. [Check calls](tools.md#decide-what-can-run) before
running tools.

## Response

| Field | Meaning |
| --- | --- |
| `message` | Assistant message to append intact |
| `outcome` | Built-in clients return `text`, `tools`, `refused`, `paused` or `truncated` |
| `stopReason`, `incomplete` | Provider stop reason and, for incomplete turns, the reason completion stopped |
| `usage` | Input and output tokens, cached input and optional `cacheWrite` |
| `usageKnown` | True when the provider reported both input and output totals |
| `model`, `requestId` | Served model and request identifier when available |

Missing token counts default to zero. Check `usageKnown` before recording
usage. Total input includes cache reads and writes. Use these counts to
[estimate the cost](catalog.md#estimate-a-turn).

## structured

`await ai.structured(input)` returns `{ value, response }`. Supply
`messages`, `schema` and a synchronous `parse(value)` that throws on
invalid input. The parser's return type determines the type of `value`.
The method accepts the other `complete` options except `tools`,
`toolChoice` and `strictSchema`. The default `mode` is `"native"`. You can
also use `"prompt"`. See how to [validate JSON](structured.md) with a port
number parser.

## Protocol clients

`chat(endpoint)`, `responses(endpoint)` and `anthropic(endpoint)`
return a `Provider`. An `Endpoint` takes `baseURL` and `key`, plus
optional `userAgent`, `limits`, `fetch`, `firstByteTimeout` and `idleTimeout`. Pass `model`, `instructions`,
`tools` and `messages` on every `complete` call at this level.

Use `withRetries` to [retry transient errors](limits.md#retry-a-transient-failure).
Inspect `ProviderError`, `AnswerError` and `overflowed` when
[handling failures](errors.md).
