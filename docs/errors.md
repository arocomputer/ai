# Troubleshoot a request

Start with what happened when you called `generate`. A `ProviderError` in this
guide is an `*ai.Error` in Go and `Error::Provider` in Rust.

- **It returned a reply.** Check `outcome` for [missing text](#the-reply-is-empty-or-stops-early) or [missing tool calls](#a-tool-call-is-missing).
- **It failed with an error.** Check for cancellation, then [inspect the status and error code](#the-provider-rejected-a-request).
- **You used `parse`.** [Check the JSON and your parser](#the-json-parser-rejected-the-answer) separately.

## The reply is empty or stops early

Check `reply.outcome` before reading `reply.text`. A tool request can
contain only calls. Even a completed text reply can be empty. On
`truncated`, check `stop` and the requested output budget. On
`paused`, decide whether to continue the Messages exchange. For
`refused`, show the user what happened.

If a stream fails after you display text, mark the reply as partial. You decide whether to start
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
an HTTP 200 stream. Error messages give the status and error code and are safe
to log. The provider's own explanation is in `detail`. It can repeat the
user's input, so keep it out of logs. Printing the error leaves it out.
In TypeScript, an `AnswerError` carries the model's reply, so keep that out of logs
too.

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

```go
package preview

import (
	"context"
	"errors"

	"aro.computer/ai"
)

func Explain(err error) string {
	var failure *ai.Error
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "Request cancelled or timed out"
	case ai.Overflowed(err):
		return "Shorten the conversation"
	case !errors.As(err, &failure):
		return "Check the application error"
	case failure.Status == 401:
		return "Check the credential for this provider"
	case failure.Status == 429:
		return "Check provider rate limits and quota"
	case failure.Code == "invalid_turn":
		return "Check the provider response format"
	}
	return "Check the request and provider status"
}
```

```rs
use ai::{Error, overflowed};

pub fn explain(error: &Error) -> &'static str {
    if overflowed(error) {
        return "Shorten the conversation";
    }
    match error {
        Error::Deadline => "Request timed out",
        Error::Provider(failure) if failure.status == 401 => {
            "Check the credential for this provider"
        }
        Error::Provider(failure) if failure.status == 429 => "Check provider rate limits and quota",
        Error::Provider(failure) if failure.code == "invalid_turn" => {
            "Check the provider response format"
        }
        Error::Provider(_) => "Check the request and provider status",
        _ => "Check the application error",
    }
}
```

`overflowed` recognizes common context-window errors. Shorten the
transcript before trying again. For `request_limit`, `response_limit`,
`event_limit` or `error_limit`, review the [byte limits](limits.md#bound-the-data).
These limits measure bytes independently of the model's context window.

## The JSON parser rejected the answer

Check that the model supports the requested schema. Ask the model
for plain JSON when using `parse`. Markdown fences and duplicate keys
can cause Ai to reject an answer before your validator runs. In Go, `Parse`
returns the rejected `Reply` with the error. In Rust, `Error::Answer` holds the
reply, and its source is your parser's error. In TypeScript, you get an
`AnswerError`. Its `reply` holds the rejected reply and the tokens it
used. The message names each field your schema rejected. If your own `parse`
threw, `cause` holds its error. Test it with a known valid value and a value
that violates your domain rules. You can [do both offline](structured.md#test-a-failure-offline).

## Usage is missing

`reply.usage` is absent when the provider omitted input or output counts.
A zero is a count the provider reported. Keep that distinction when
[estimating costs](catalog.md#estimate-a-turn).
