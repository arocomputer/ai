# Client reference

The client, its helpers and types come from `@arocomputer/ai`, or
`aro.computer/ai` in Go. Everything else has its own import. This page uses the
TypeScript names. [Names in Go](#names-in-go) lists the ones that differ.

| Add to the import | What it has |
| --- | --- |
| `/models` | [Catalog, costs, token budgets and discovery](catalog.md) |
| `/protocols` | [Protocol clients](#protocol-clients) and `retry`. In Go these are in the main package. |
| `/openrouter` | [`begin` an OpenRouter sign-in](accounts.md#sign-in-with-openrouter) |
| `/opencode` | [Read OpenCode Go `usage`](accounts.md#use-opencode-go) |
| `/chatgpt` | [ChatGPT sign-in](chatgpt.md) |
| `/test` | [`script` a model's replies](testing.md) in your tests. In Go it's `/aitest`. |
| `/credentials` | [Check a key](accounts.md#check-a-key-before-saving-it), in Go only |

In TypeScript, import a topic as a namespace, such as
`import * as models from "@arocomputer/ai/models"`, so short names like
`models.load` stay clear. See the
[public exports](../ts/index.ts), [client options](../ts/client/connect.ts)
and [turn types](../ts/turn.ts) for the TypeScript definitions, or
[every exported Go type](https://pkg.go.dev/aro.computer/ai). If you wrote
code for 0.1.1, [move to the short names](migrate.md).

## Names in Go

Capitalize a TypeScript name to get the Go one, so `maxTokens` is `MaxTokens` and
`baseURL` is `BaseURL`. These differ.

| TypeScript | Go |
| --- | --- |
| `key` as a function | `KeyFunc` |
| `key: ""` | Leave `Key` out |
| `signal` | The context, the first argument of every call |
| `fetch` | `HTTPClient` |
| `timeout: 30_000` | `Timeout: ai.Timeout{Total: 30 * time.Second}` |
| `stream.reply` | `Reply` on the last event of `client.Stream` |
| `schema`, `parse` and `mode` for `parse` | `ai.JSON[T]{Schema, Parse, Prompt}` |
| `tool({ ... })` | `ai.JSONTool[T](ai.Tool{...})` |
| `{ name: "lookup" }` as a choice | `ai.Named("lookup")` |
| `"tools"` as an outcome | `ai.OutcomeTools` |
| `ProviderError` | `*ai.Error` |
| `AnswerError` | An `error`, beside the rejected `Reply` |
| `requestId` | `RequestID` |
| `models.find(catalog, name)` | `catalog.Find(name)` |
| `models.cost(model, reply)` | `model.Cost(reply)` |
| `models.budget(limits, need)` | `limits.Budget(need)` |

## connect

`connect("provider/model", options)` returns a stateless client with
`generate`, `stream`, `parse` and `probe` methods. Start with a
[provider](providers.md). Everything after the first slash is the model ID.
Creating a client makes no request.

| Option | Meaning |
| --- | --- |
| `key` | Required string or async function receiving a renewal flag. Use `""` for your own server without authentication. Hosted providers need a key. |
| `baseURL` | Trusted API root, required for custom servers, Azure and Bedrock |
| `protocol` | `responses`, `chat` or `anthropic` override for custom, llama.cpp, OpenAI, Anthropic and OpenCode Go routes |
| `namespace` | Tool namespace for Responses, required for `chatgpt` |
| `app` | Your application's name and version, sent as the user agent. OpenCode Go requires it. |
| `timeout` | Milliseconds for the whole turn, or [`{ total, firstByte, idle }`](limits.md#set-a-deadline) |
| `retries` | Additional attempts after transient failures, default zero |
| `limits` | Optional [byte limits](limits.md#bound-the-data) |
| `fetch` | Optional transport taking a URL and `RequestInit` and returning a promise of a web Response |

## generate

`await ai.generate(turn)` returns one `Reply`. Supply `messages` on
every turn. All other fields below are optional.

| Field | Meaning |
| --- | --- |
| `messages` | Ordered [conversation](usage.md) of user, assistant and tool messages |
| `instructions` | Instructions for this request, empty by default |
| `tools` | List of tool names, descriptions and argument schemas, empty by default |
| `choice` | [Allow, require or disable tools](tools.md#choose-a-tool) or select one by name |
| `maxTokens` | Most tokens to generate, including thinking. ChatGPT plans reject it. |
| `effort` | Reasoning level, passed to the provider unchanged. [Claude models before Opus 4.6](providers.md#set-the-effort-on-claude) don't accept one |
| `session` | Conversation ID for gateway routing or caching |
| `schema`, `strict` | Request a JSON Schema or validator schema and optionally require native support. The caller validates the reply. |
| `signal` | Abort signal for cancellation or a deadline |
| `onRetry` | Synchronous callback with `attempt`, `status`, `code` and `wait` in milliseconds |
| `onStats` | Synchronous callback for [attempt metrics](limits.md#measure-latency) |

## stream

`ai.stream(turn)` takes the same fields as `generate` and starts the request.
Loop over it once with `for await` to read text, then `await stream.reply` for
the `Reply`. Both fail with the same error. Breaking out of the loop cancels the
request. Aborting `signal` also stops the loop, even with text left to read. See [Stream a reply](stream.md).

## parse

`await ai.parse(turn)` returns `{ value, reply }`. Supply `messages`,
and a `schema` from [Zod or a similar library](structured.md#choose-a-validator),
which also gives `value` its type. With plain JSON Schema, add a synchronous
`parse(value)` that returns the value or throws. The method accepts the
other `generate` fields except `tools`, `choice` and `strict`. The default
`mode` is `"native"`. You can also use `"prompt"`. See how to
[validate JSON](structured.md) for a port number.

## probe

`ai.probe(options)` [checks selected behaviors](evaluate.md) on the
connected model using synthetic messages. Every selected check sends
requests. Pass `signal` for cancellation and `session` when your provider
requires one. The result has an entry for each selected check. See
`ProbeOptions`, `ProbeCheck` and `ProbeResult` for the types.

## Messages

| Role | Build it with | Fields |
| --- | --- | --- |
| `user` | `user(text)` | `text` |
| `assistant` | `reply.message` | `text`, `calls` and optional protocol-specific `native` items |
| `tool` | `answer(call, output)` | Matching `id`, `name` and string `output` |

A `Tool` has a `name`, `description` and `schema` for its arguments. Build it with
[`tool`](tools.md#parse-a-typed-batch) to check and type them with `decode`.
A proposed `Call` has an `id`, `name` and `arguments` containing the
original JSON text. [Check calls](tools.md#decide-what-can-run) before
running tools.

## Reply

| Field | Meaning |
| --- | --- |
| `text` | The whole text, empty for a tool-only reply |
| `calls` | Proposed tool calls, empty unless the outcome is `tools` |
| `message` | Assistant message to append intact |
| `outcome` | `text`, `tools`, `refused`, `paused` or `truncated`. Only the first two are complete. |
| `stop` | The provider's own reason for stopping |
| `usage` | Input and output tokens, `cached` input and optional `cacheWrite` tokens. Absent when the provider didn't report it. |
| `model`, `requestId` | Served model and request identifier when available |

Total input includes cache reads and writes. Use these counts to
[estimate the cost](catalog.md#estimate-a-turn).

## Protocol clients

Import `chat`, `responses` and `anthropic` from `@arocomputer/ai/protocols`.
Call one with an endpoint to
get a `Provider`. An `Endpoint` takes `baseURL` and `key`, plus
optional `app`, `limits`, `fetch` and `timeout: { firstByte, idle }`. Pass `model`,
`instructions`, `tools` and `messages` on every `generate` call at this level.
These clients also accept `onText`, a synchronous callback for live text.
`responses` takes a second argument with `reasoning`, `namespace` and
`isolateNamedTool`, which adjust the request for a server.

Use `retry` from the same import to [retry transient errors](limits.md#retry-a-transient-failure).
Inspect `ProviderError`, `AnswerError` and `overflowed` when
[handling failures](errors.md).
