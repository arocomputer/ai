# Troubleshoot a request

Start with what happened when you called `complete`.

- **It returned a reply.** Check `outcome` for [missing text](#the-reply-is-empty-or-stops-early) or [missing tool calls](#a-tool-call-is-missing).
- **It threw an error.** Check for cancellation, then [inspect the status and error code](#the-provider-rejected-a-request).
- **You used `structured`.** [Check the JSON and your parser](#the-json-parser-rejected-the-answer) separately.

## The reply is empty or stops early

Check `turn.outcome` before reading `message.text`. A tool request can
contain only calls. Even a completed text reply can be empty. On
`truncated`, check `stopReason` and the requested output budget. On
`paused`, decide whether to continue the Messages exchange. For
`refused`, show the user what happened.

If the promise rejects after `onText` runs or the iterator throws after
you display text, mark the reply as partial. You decide whether to start
over. The [retry helper](limits.md#retry-a-transient-failure) stops retrying
as soon as it delivers text.

A `ProviderError` with `stream_interrupted` means the connection closed
before the expected terminal event. Check [first-byte and idle timeouts](limits.md#set-a-deadline)
for stalled connections.

## A tool call is missing

Incomplete turns expose no calls. A duplicate call ID, malformed JSON
or missing tool identity can reject the whole batch with `invalid_turn`.
Ai also rejects a completed Responses batch with an unfinished announced
call, conflicting Messages input, or a Chat Completions call paired with
`stop` instead of `tool_calls`. Check whether the server honored your
[tool choice](tools.md#choose-a-tool).
Check the server's streaming protocol and [tool support](catalog.md).
Never reconstruct a tool call from partial text.

## The provider rejected a request

Handle cancellation first. Then check `ProviderError.status` and `code`.
Local failures use status zero. A provider can report an error inside
an HTTP 200 stream. Error messages give the status and code and are safe
to log. The provider's own explanation is in `detail`. It can repeat the
user's input, so keep it out of logs.

```ts
import { overflowed, ProviderError } from "@arocomputer/ai"

export function explain(error: unknown, signal: AbortSignal) {
  if (signal.aborted) return "Request cancelled or timed out"
  if (overflowed(error)) return "Shorten the conversation"
  if (!(error instanceof ProviderError)) return "Check the application error"
  if (error.status === 401) return "Check the credential for this provider"
  if (error.status === 429) return "Check provider rate limits and quota"
  if (error.code === "invalid_turn") return "Check the provider response format"
  return "Check the request and provider status"
}
```

`overflowed` recognizes common context-window errors. Shorten the
transcript before trying again. For `request_limit`, `response_limit`,
`event_limit` or `error_limit`, review the [byte limits](limits.md#bound-the-data).
These limits measure bytes independently of the model's context window.

## The JSON parser rejected the answer

Check that the model supports the requested schema. Ask the model
for plain JSON when using `structured`. Markdown fences and duplicate keys
can cause Ai to reject an answer before your parser runs. Either way you get
an `AnswerError`. Its `response` holds the rejected reply and the tokens it
used. If your parser threw, `cause` holds the original error. If the parser itself throws,
test it with a known valid value and a value that violates your domain
rules. The [port example](structured.md#test-a-failure-offline) exercises
both paths offline.

## Usage shows zero

Check `usageKnown`. If the provider omitted input or output counts, a
displayed zero can mean missing data. Keep that distinction when
[estimating costs](catalog.md#estimate-a-turn).
