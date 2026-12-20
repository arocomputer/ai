# Move to the short names

Ai 0.1 used longer names. The new ones do the same work, and the old ones are
gone, so the compiler points at each line to change. Conversations you saved
with 0.1 still work, because messages keep their format.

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

| TypeScript 0.1 | Now | Go 0.1 | Now |
| --- | --- | --- | --- |
| `complete` | `generate` | `Complete` | `Generate` |
| `structured` | `parse` | `ai.Structured`, `ai.Answer` | `client.Parse`, `ai.JSON` |
| `parseCalls` | `decode` | `ai.ParseCalls` | `ai.Decode` |
| `Connection` | `Options` | `Connection` | `Options` |
| `Response` | `Reply` | `Response` | `Reply` |
| `Diagnostics`, `onDiagnostics` | `Stats`, `onStats` | `Diagnostics`, `OnDiagnostics` | `Stats`, `OnStats` |
| `ToolChoice`, `toolChoice` | `Choice`, `choice` | `ToolChoice` | `Choice` |
| `apiKey` | `key` | `APIKey` | `Key` |
| `baseURL` | `url` | `BaseURL` | `URL` |
| `userAgent` | `app` | `UserAgent` | `App` |
| `maxOutput` | `max` | `MaxOutput` | `Max` |
| `strictSchema` | `strict` | `StrictSchema` | `Strict` |
| `parameters` on a tool | `schema` | `Parameters` | `Schema` |
| `firstByteTimeout`, `idleTimeout` | `timeout: { first, idle }` | `FirstByteTimeout`, `IdleTimeout` | `Timeout{First, Idle}` |
| `maxAttempts` | `attempts` | `MaxAttempts` | `Attempts` |
| `cacheWrite`, `cacheRead` | `written`, `cached` | `CacheWrite`, `CacheRead` | `Written`, `Cached` |

In the stats, `requestBytes`, `responseBytes`, `elapsedMs`, `firstTextMs` and
`tokensPerSecond` are now `sent`, `received`, `elapsed`, `first` and `speed`.
Go follows the same pattern.

## Check these by hand

- **Live text.** `onText` is gone from the connected client. Loop over
  [`stream`](stream.md) instead.
- **Unfinished replies.** `incomplete` is gone. A reply is complete when its
  `outcome` is `text` or `tools`. `stop` holds the provider's own reason and
  replaces `stopReason`.
- **Unknown usage.** `usageKnown` is gone. `usage` is absent in TypeScript and
  nil in Go when the provider didn't report it.
- **Retry waits.** `delayMs` and `retryAfter` are both `wait`. In TypeScript
  `retryAfter` was in seconds, and `wait` is in milliseconds.
- **Results.** `parse` returns `{ value, reply }`, and a stream's last event
  carries `reply`. Both used to say `response`.
- **Your own errors.** `new ProviderError(message, { status, code, wait })`
  takes its details by name.
- **ChatGPT plans.** They set their own output limit. `max` is now an error
  there instead of being ignored.