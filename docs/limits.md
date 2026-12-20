# Set limits and retries

[Set a deadline](#set-a-deadline) to stop a slow request. [Limit the data](#bound-the-data)
to cap the size of a request or response. If a provider is temporarily
unavailable, [retry the request](#retry-a-transient-failure) before the
user sees any text.

## Set a deadline

In the current source build, set any of these options on `connect`.
All are positive integer milliseconds and default to no timeout.

| Setting | Stops the request when |
| --- | --- |
| `timeout` | The whole turn runs out of time, including key lookup, renewals, retries and waits |
| `firstByteTimeout` | The first nonempty body chunk hasn't arrived since the HTTP request started |
| `idleTimeout` | No further body bytes arrive after the first chunk |

A heartbeat resets the idle timer. Keep a total deadline when a provider
can keep a connection open without sending an answer. The total deadline
raises `TimeoutError`. A first-byte or idle timeout raises `ProviderError`
with code `first_byte_timeout` or `idle_timeout`.

Pass `signal: AbortSignal.timeout(30_000)` to `complete` for a 30-second
deadline. To support a Cancel button, pass an `AbortController`'s signal
and call `controller.abort()` when the user cancels. Combine signals with
`AbortSignal.any` when either event should stop the request.

Use a positive integer `maxOutput` to request an output token budget.
Chat Completions and Messages send `max_tokens`. On Claude it covers thinking
as well as the answer, so leave room for both. Responses sends `max_output_tokens` and omits
it for namespaced requests such as ChatGPT plan access. Enforce hard
spending limits in your application.

## Bound the data

Set `limits` on `connect` in bytes. For example, `limits: { event: 524288 }`
caps a single server-sent event at 512 KiB. Other limits keep their defaults.

| Key | Default | What it counts |
| --- | --- | --- |
| `request` | 8 MiB | One serialized request body |
| `response` | 16 MiB | Decoded response bodies across a request and its credential renewal |
| `event` | 2 MiB | One server-sent event |
| `error` | 64 KiB | One HTTP error body |

Exceeding a limit raises a non-retryable `ProviderError` with code
`request_limit`, `response_limit`, `event_limit` or `error_limit`.
Reduce the data or review the limit before making another request.

## Retry a transient failure

Retries are opt-in. In the current source build, set `retries: 2` on
`connect` for up to three attempts. This applies to `complete`, `stream`
and `structured`. Providers may bill each attempt. Use `onRetry` on the
turn to see the failed attempt number, HTTP status, error code and planned
`delayMs`. A connection ending before the terminal event raises
`stream_interrupted` across all three protocols.

For control over the retry budget and slow-attempt threshold, wrap a
lower-level provider such as `chat`, `responses` or `anthropic` with
`withRetries`.

To try this with a [local server](providers.md#local-servers), save the
example as `retry.mts`, set `MODEL` and adjust the URL and key for your
server. Run `bun retry.mts` or `node retry.mts`. The reply goes to standard
output and each attempt's timing goes to standard error.

```ts
import { chat, withRetries } from "@arocomputer/ai"

const local = chat({ baseURL: "http://127.0.0.1:11434/v1", key: "" })
const client = withRetries(local, undefined, {
  maxAttempts: 2,
  budget: 10_000,
  slow: 3_000,
})
const turn = await client.complete({
  model: process.env.MODEL!,
  instructions: "",
  tools: [],
  messages: [{ role: "user", text: "What does port in use mean?" }],
  signal: AbortSignal.timeout(12_000),
  onText: (text) => process.stdout.write(text),
  onDiagnostics: ({ requests, firstTextMs, elapsedMs }) => {
    console.error({ requests, firstTextMs, elapsedMs })
  },
})
if (turn.outcome !== "text") throw new Error(turn.stopReason ?? turn.outcome)
```

Here `maxAttempts: 2` allows one retry. Ai skips it if the first attempt
took more than three seconds or if the wait would push total elapsed time
past ten seconds. The 12-second abort signal can also stop a request
already in progress.

By default, `withRetries` allows four attempts, a 60-second retry budget and a
20-second threshold for a slow attempt. If the provider sends a valid
`Retry-After` delay or date, Ai waits that long or stops if the wait
exceeds the remaining budget. Use whole seconds or an HTTP date.
With a missing or malformed header, the wait starts at up to one second and
doubles up to 30 seconds. Ai shortens each of these waits by a random amount,
at most half, so clients that failed together don't all return together. Errors with code `insufficient_quota` or
`billing_hard_limit_reached` stop immediately, even on HTTP 429.

Once `onText` receives any text, Ai won't replay the request.
[Credential renewal after a 401](providers.md#renew-a-credential) happens
within an attempt. To see a retry without a server, run `bun test/consumer/retry.ts`
in the [example checkout](first.md#run-the-example). The first attempt
gets a scripted 503 response. The second succeeds and prints `Ready 2`.

## Measure latency

`onDiagnostics` receives one record per attempt. A renewal can raise
`requests` to two within a record. Compare `firstTextMs` with `elapsedMs`
to distinguish a slow start from a long answer. A tool-only response
may have no first text time.

On a valid response, `outcome` records how the attempt ended.
When usage is known, `tokensPerSecond` is output tokens divided by the
attempt's elapsed seconds, including startup. Compare requests using the
same timing convention.

The record also includes `requestBytes`, `responseBytes` and the last
`requestId` when available. Keep callbacks synchronous. Treat request IDs
and model names as untrusted provider data and keep prompts, keys and
raw responses out of logs.
