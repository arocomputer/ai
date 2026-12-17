# Limits and retries

A preview assistant should stop waiting when the developer closes the
window. It should also avoid printing the same sentence twice if a
request fails halfway through. Handle time, data volume and retries
separately.

## Set a deadline

Pass `signal: AbortSignal.timeout(30_000)` to `complete` for a 30-second
deadline. To support a Cancel button, pass an `AbortController`'s signal
and call `controller.abort()` when the user cancels. Combine signals with
`AbortSignal.any` when either event should stop the request.

Use a positive integer `maxOutput` to request an output token budget.
Chat Completions sends `max_tokens`. Messages can raise `max_tokens` to
cover a thinking budget. Responses sends `max_output_tokens` and omits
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

Retries are opt-in. Wrap a lower-level provider such as `chat`,
`responses` or `anthropic` with `withRetries`. This example uses a local
Chat Completions server and a maximum of two attempts.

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

Here a failed attempt lasting more than three seconds ends the retry
sequence. A retry whose wait would push elapsed time past ten seconds
also stops. The abort signal bounds work already in progress.

The defaults allow four total attempts, a 60-second retry budget and a
20-second slow threshold. Ai honors `Retry-After` seconds or dates within
the budget and otherwise backs off exponentially. Retries stop once any
text reaches `onText`. A [401 renewal](providers.md#renew-a-credential)
is separate. Run the [offline retry example](../examples/retry.ts) to
see one 503 followed by success.

## Measure latency

`onDiagnostics` receives one record per attempt. A renewal can raise
`requests` to two within a record. Compare `firstTextMs` with `elapsedMs`
to distinguish a slow start from a long answer. A tool-only response
may have no first text time.

The record also includes `requestBytes`, `responseBytes` and the last
`requestId` when available. Keep callbacks synchronous. Treat request IDs
and model names as untrusted provider data and keep prompts, keys and
raw responses out of logs.
