# Move to the short names

Ai 0.1.2 has shorter names than 0.1.1. They do the same work, and the old ones are
gone. Go's compiler finds every old name. TypeScript misses an old option in an
object you build first and pass later, and Ai then ignores it. Search your code
for the old names in the tables below, especially `apiKey`, `maxOutput`,
`toolChoice` and `strictSchema`. Conversations you saved with 0.1.1 still work,
because messages keep their format.

## Connect

Put the provider and model in one string.

```ts
import { connect } from "@arocomputer/ai"

// Before: connect({ provider: "openai", model: "gpt-5", apiKey: "...", timeout: 30_000, idleTimeout: 5_000 })
export const ai = connect("openai/gpt-5", { key: "...", timeout: { total: 30_000, idle: 5_000 } })
```

In Go, write `ai.Connect("openai/gpt-5", ai.Options{Key: key})`. Ai now needs
Go 1.27.

## Rename

| TypeScript 0.1.1 | Now | Go 0.1.1 | Now |
| --- | --- | --- | --- |
| `complete` | `generate` | `Complete` | `Generate` |
| `structured` | `parse` | `ai.Structured`, `ai.Answer` | `client.Parse`, `ai.JSON` |
| `parseCalls` | `decode` | `ai.ParseCalls` | `ai.Decode` |
| `ToolSpec` | `Tool` | `ai.TypedTool` | `ai.Tool` |
| `Connection` | `Options` | `Connection` | `Options` |
| `Response` | `Reply` | `Response` | `Reply` |
| `Diagnostics`, `onDiagnostics` | `Stats`, `onStats` | `Diagnostics`, `OnDiagnostics` | `Stats`, `OnStats` |
| `ToolChoice`, `toolChoice` | `Choice`, `choice` | `ToolChoice` | `Choice` |
| `apiKey` | `key` | `APIKey` | `Key` |
| `userAgent` | `app` | `UserAgent` | `App` |
| `maxOutput` | `maxTokens` | `MaxOutput` | `MaxTokens` |
| `strictSchema` | `strict` | `StrictSchema` | `Strict` |
| `parameters` on a tool | `schema` | `Parameters` | `Schema` |
| `firstByteTimeout`, `idleTimeout` | `timeout: { firstByte, idle }` | `FirstByteTimeout`, `IdleTimeout` | `Timeout{FirstByte, Idle}` |
| `timeout` | the same, or `timeout: { total }` | `Timeout: d` | `Timeout: ai.Timeout{Total: d}` |
| `maxAttempts` | `attempts` | `MaxAttempts` | `Attempts` |
| `inputTokens`, `outputTokens` in a probe | `input`, `output` | `InputTokens`, `OutputTokens` | `Input`, `Output` |
| `cacheRead` in a cost | `cached` | `CacheRead` | `Cached` |

In the stats, `requestBytes`, `responseBytes`, `elapsedMs`, `firstTextMs` and
`tokensPerSecond` are now `sent`, `received`, `elapsed`, `firstText` and `speed`.
Go follows the same pattern. Probe results also use `elapsed` and `firstText`.

## Import by topic

The client stays in `@arocomputer/ai` and `aro.computer/ai`. The rest moved.

| TypeScript 0.1.1 | Now | From |
| --- | --- | --- |
| `loadCatalog`, `parseCatalog` | `load`, `parse` | `@arocomputer/ai/models` |
| `source`, `Model` | the same | `@arocomputer/ai/models` |
| `find`, `listModels`, `unsupported`, `discover` | `find`, `list`, `unsupported`, `discover` | `@arocomputer/ai/models` |
| `tokenBudget`, `costBreakdown` | `budget`, `cost` | `@arocomputer/ai/models` |
| `estimateCost(model, reply)` | `cost(model, reply)?.total` | `@arocomputer/ai/models` |
| `chat`, `anthropic` | the same | `@arocomputer/ai/protocols` |
| `responses(endpoint, reasoning, namespace)` | `responses(endpoint, { reasoning, namespace })` | `@arocomputer/ai/protocols` |
| `RetryPolicy` | the same | `@arocomputer/ai/protocols` |
| `withRetries(client, onRetry, policy)` | `retry(client, policy)`, with `onRetry` on the request | `@arocomputer/ai/protocols` |
| `beginOpenRouter` | `begin` | `@arocomputer/ai/openrouter` |
| `openCodeGoUsage`, `GoMeter` | `usage`, `Meter` | `@arocomputer/ai/opencode` |

| Go 0.1.1 | Now |
| --- | --- |
| `ai.LoadCatalog`, `ai.ParseCatalog`, `ai.Discover` | `models.Load`, `models.Parse`, `models.Discover` |
| `ai.CatalogSource` | `models.Source` |
| `model.CostBreakdown`, `model.EstimateCost` | `model.Cost`, whose `Total` is the estimate |
| `model.Cost`, the price object | `model.Prices` |
| `ai.ModelFilter` | `models.Filter` |
| `ai.BeginOpenRouter`, `ai.OpenRouterSignIn` | `openrouter.Begin`, `openrouter.Attempt` |
| `ai.OpenRouterOptions` | `openrouter.Options` |
| `ai.OpenCodeGoUsage`, `ai.GoAccount` | `opencode.Usage`, `opencode.Account` |
| `ai.GoUsage`, `ai.GoMeter` | `opencode.Windows`, `opencode.Meter` |

Go's protocol clients stay in `aro.computer/ai`, where `ai.WithRetries` is now
`ai.Retry`.

## Check these by hand

- **Live text.** `onText` is gone from the connected client. Loop over
  [`stream`](stream.md) instead. On Go's protocol clients, `OnText` moved from
  `Turn` to `Request`.
- **Unfinished replies.** `incomplete` is gone. A reply is complete when its
  `outcome` is `text` or `tools`. `stop` holds the provider's own reason and
  replaces `stopReason`.
- **Unknown usage.** `usageKnown` is gone. `usage` is absent in TypeScript and
  nil in Go when the provider didn't report it.
- **Retry waits.** `delayMs` and `retryAfter` are both `wait`, and Go's `Delay`
  is `Wait`. In TypeScript
  `retryAfter` was in seconds, and `wait` is in milliseconds.
- **Retry callbacks.** In TypeScript `onRetry` gets one object with `attempt`,
  `wait`, `status` and `code`. `withRetries` passed the attempt and the error.
- **Results.** `parse` returns `{ value, reply }` instead of `{ value, response }`.
- **Streams.** In TypeScript the loop gives you text instead of events, and the
  completed turn is `await stream.reply`. The `StreamEvent` type is gone. The request now starts when you call
  `stream`, before the loop. Go still yields events, and the last one carries
  `Reply`.
- **Tools in Go.** `Decode` takes the same `[]ai.Tool` as the turn, so pass the
  tool itself where you passed its `Tool` field.
- **Your own providers.** A TypeScript `Provider` returns the new `Reply`, so set its
  `text`, `calls` and `outcome`. A tool's `parse` is now optional, so check that
  it exists before you call it yourself.
- **Your own errors.** `new ProviderError(message, { status, code, wait })`
  takes its details by name.
- **ChatGPT plans.** They set their own output limit. On a `chatgpt` connection
  `maxTokens` is now an error instead of being ignored. If you call `responses`
  yourself, leave it out on a plan, because `responses` now sends it.
- **ChatGPT sign-in.** `testOrigin` is gone. In TypeScript, pass your own `fetch`.
  In Go, drop the last argument and use `chatgpt.WithHTTPClient`.