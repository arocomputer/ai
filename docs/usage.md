# Using Ai

[`connect`](../README.md#stream-a-turn) binds a provider, credential and model.
Each call to `complete` receives the conversation you want the model to see.
Keep the transcript in your application and pass it back to continue a turn.

[Providers](#providers) · [Outcomes](#outcomes-and-structured-answers) ·
[Budgets and retries](#budgets-and-retries) · [Tools](#tools) ·
[Model discovery](#discover-models) · [ChatGPT](#chatgpt-plan-access)

## Providers

| Provider | Default protocol | Credential |
| --- | --- | --- |
| `openai` | Responses | API key |
| `anthropic` | Messages | API key |
| `custom` | Chat Completions | Key or empty string for a local server. Supply a trusted `baseURL` such as `http://127.0.0.1:11434/v1` |
| `chatgpt` | Responses | Authorized ChatGPT plan access token. Set an app-specific tool `namespace` |

Specify `protocol` as `responses`, `anthropic` or `chat` for a custom service.
Keys can be strings or async functions. A function receives `false` on the
first request and `true` for one renewal after a 401. Requests reject redirects.
Pass an AbortSignal as `signal` to cancel a turn. Applications can supply a trusted
`fetch` implementation to enforce their network policy. It must respect `signal`
and reject redirects.

## Outcomes and structured answers

Built-in clients return an `outcome` and a provider `stopReason`. Only `tools`
contains executable proposals. A `text` result can be empty. A `refused`,
`paused` or `truncated` result sets `incomplete` for existing callers. The
application decides whether to resume a paused Messages turn. A transport
interruption, malformed call, duplicate ID or unsupported terminal state
rejects the promise. Deltas are provisional until completion.

For a final typed answer, use [`ai.structured`](../examples/structured.ts) with
a JSON schema and a local `parse(value)` function that throws on invalid data.
It returns `{ value, response }`. Native mode requests strict JSON schema on
Chat and Responses or `output_config.format` on Messages. Check model support
first. For prompt-only guidance choose `mode: "prompt"` explicitly. Both modes
reject incomplete answers, calls and invalid JSON before invoking your parser.
The low-level `complete({ schema })` leaves validation to the caller.

## Budgets and retries

Pass a positive integer `maxOutput` to `complete` to request an output token
budget. Responses sends `max_output_tokens` for ordinary API requests. Namespaced
Responses omits it for plan compatibility. Chat Completions sends `max_tokens`.
Anthropic Messages sends `max_tokens` and may raise it for a thinking budget.
These are provider requests. Enforce hard cost and time limits in your application.

Set `limits` on the connection in bytes. Defaults are 8 MiB per serialized
`request`, 16 MiB of decoded `response` across a request and its renewal,
2 MiB per SSE `event` and 64 KiB per HTTP `error` body. Overflow cancels the
read and raises a non-retryable ProviderError with code `request_limit`,
`response_limit`, `event_limit` or `error_limit`. Set a deadline with
`signal: AbortSignal.timeout(30_000)`.

Pass `onDiagnostics` on a turn for request count, serialized request and
decoded response bytes, elapsed milliseconds, time to first text and the
last request ID when available. One callback covers an attempt including
401 renewal. Each retry produces a separate record. Keep callbacks synchronous
and treat IDs and model names as untrusted provider data.

The low-level clients `chat`, `responses` and `anthropic` can be wrapped in
[`withRetries`](../examples/retry.ts). It honors Retry-After seconds or dates within the
time budget. Set `maxAttempts` to change the default of four attempts.
Retries stop after the first delivery to `onText`. Use an
AbortSignal to interrupt an in-flight request. Credential renewal on HTTP 401
is separate from transient retries.

## Tools

Use the client from the [quick start](../README.md#stream-a-turn). This
example allows one local tool that reads the current time. The
[offline example](../examples/tools.ts) shows the full exchange.

```ts
import type { Message } from "@arocomputer/ai"

const messages: Message[] = [{ role: "user", text: "What time is it in UTC?" }]
const tools = [{
  name: "utc", description: "Current UTC time",
  parameters: { type: "object", properties: {}, additionalProperties: false },
}]
const turn = await ai.complete({ messages, tools })
if (turn.incomplete) throw new Error(turn.incomplete)
messages.push(turn.message)
for (const call of turn.message.calls) {
  if (call.name !== "utc" || JSON.stringify(JSON.parse(call.arguments)) !== "{}")
    throw new Error("Unexpected tool call")
  messages.push({ role: "tool", id: call.id, name: call.name, output: new Date().toISOString() })
}
if (turn.message.calls.length) {
  const next = await ai.complete({ messages, tools })
  if (next.incomplete || next.message.calls.length) throw new Error("Expected a final answer")
  console.log(next.message.text)
}
```

Never run a tool from a partial stream. Validate every call and enforce the
application's permissions. Keep the returned assistant message intact when
continuing the conversation. It may carry signed or encrypted provider data.

## Token usage

The provider may return `model` and `requestId`. Usage includes cache reads
(`cached`) and writes (`cacheWrite`) in total input. Missing counts default to
zero for compatibility. Check `usageKnown` before treating totals as measured.

## Discover models

`source` is the [models.dev](https://models.dev) catalog URL. The library never
downloads the catalog implicitly. You can cache the document or use a reviewed
snapshot in CI.

```ts
import { find, parseCatalog, source } from "@arocomputer/ai"

const response = await fetch(source)
if (!response.ok) throw new Error("Catalog unavailable")
const catalog = parseCatalog(await response.json())
const model = find(catalog, "openai/" + process.env.MODEL)
console.log(model.protocol, model.tools, model.context, model.cost)
```

Import `unsupported` and `estimateCost` from `@arocomputer/ai`.
Use `unsupported(model, { tools: true, structured: true, context: 8192 })`
for a list of unmet or unknown requirements. Use `estimateCost(model, turn)`
for a flat USD text-token estimate. Pick the model that was actually served.
Unknown usage, missing applicable prices and unsupported pricing tiers return
`undefined`. A known free turn returns zero.

The catalog describes possible endpoints and environment variable names.
Treat these as untrusted metadata. Choose trusted destinations and credentials
in your application. Account permissions and actual prices come from the provider.

## ChatGPT plan access

For eligible [local open-source clients](https://developers.openai.com/siwc/token-sharing-open-source),
`@arocomputer/ai/chatgpt` provides `begin`, `refresh`, `models` and `revoke`.
Pass your app name, persistent opaque per-host ID and optional previous account
to `begin({ app, hostId, previous })`. Open the returned URL in the system browser.
Pass the address from `await attempt.callback` to `await attempt.finish(address)`,
and call `attempt.close()` in a finally block. Keep URLs and credentials private.

Store each returned account securely under its own registration and subject.
Serialize refreshes, persist the rotated account before releasing the lock,
and clear credentials on sign-out even when revocation fails. Use `models` with
an access token to discover that account's eligible models. Never import a
credential from another application. No Claude subscription tokens are supported.
