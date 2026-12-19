# Stream a model turn in Go

This module is the Go client for Ai. It uses only the Go standard library and
needs no Node process. It speaks Responses, Chat Completions and Anthropic
Messages with the same behavior as the [TypeScript client](../README.md), and
both run the same [portable fixtures](../fixtures/README.md). The application
owns history, validation, authorization and tool execution.

## Try a local model

Start a [llama.cpp server](../docs/providers.md#local-servers) with the alias
`local`. In a separate Go 1.26 or newer project, point Go at this checkout.
There is no separate Go release yet.

```sh
go mod init example.org/demo
go mod edit -replace github.com/arocomputer/ai/go=/path/to/ai/go
go get github.com/arocomputer/ai/go
```

Save this as `main.go` and run `go run .`.

```go
package main

import (
    "context"
    "fmt"
    "log"
    "time"

    "github.com/arocomputer/ai/go"
)

func main() {
    ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
    defer cancel()
    client, err := ai.Connect(ai.Connection{
        Provider: "llama.cpp", Model: "local",
    })
    if err != nil {
        log.Fatal(err)
    }
    reply, err := client.Complete(ctx, ai.Turn{
        Messages:  []ai.Message{{Role: "user", Text: "What is a mutex?"}},
        MaxOutput: 256,
        OnText:    func(delta string) { fmt.Print(delta) },
    })
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println("\nOutcome", reply.Outcome)
}
```

## Connect to a provider

`ai.Connect` takes the same settings as the TypeScript `connect`, and the
[provider guide](../docs/providers.md) applies to both.

| `Provider` | Default protocol |
| --- | --- |
| `openai`, `azure` | Responses |
| `anthropic` | Messages |
| `google`, `openrouter`, `opencode-go`, `ollama`, `ollama-cloud`, `llama.cpp`, `amazon-bedrock`, `custom` | Chat Completions |

Set `Protocol` to `ai.ProtocolResponses`, `ai.ProtocolChat` or
`ai.ProtocolAnthropic` for `custom`, `llama.cpp`, `openai`, `anthropic` and
`opencode-go`. `custom`, `azure` and `amazon-bedrock` need a `BaseURL`.
`opencode-go` needs a `UserAgent` and a `Session` on every turn.

Set `APIKey`, or `KeyFunc` to supply a token per request. `KeyFunc` is asked
to renew once after an HTTP 401. Leave both empty for an anonymous local server.

Remote credentials need HTTPS. Plain HTTP works for `localhost` or a
loopback address, or without a key. Most named providers accept only their
public address. `custom`, `llama.cpp`, `openai` and `anthropic` send the key
to the `BaseURL` you set, so set one only for a server you trust with it. Redirects are never followed. `HTTPClient` replaces the default
client, and its transport must honor request cancellation. There is no default timeout, so bound each turn with the context,
`Timeout`, `FirstByteTimeout` or `IdleTimeout`. `Retries` is off by default
and never replays a turn once text has reached `OnText`.

Requests have an 8 MiB encoded limit, responses 16 MiB, SSE events 2 MiB and
error bodies 64 KiB. Change them with `Limits`.

## Continue a tool turn

Treat `OnText` as provisional. Wait for a successful return before using
`reply.Message`. `reply.UsageKnown` is false when the server omitted token
counts.

- For `text`, use the final message. If you supplied `Schema`, validate the
  answer in your application.
- For `tools`, check the entire batch against your allowlist, schema and
  permissions before using the raw JSON arguments. Append the returned
  message unchanged, then one `ai.Message{Role: "tool", ID: call.ID,
  Output: result}` per call. Send the updated history in the next turn.
  Keep `Message.Native` with the same provider.
- For `refused`, `truncated` or `paused`, the client withholds tool calls,
  and `reply.Incomplete` holds the reason. Only a paused turn with no pending
  call keeps its native replay data. Decide whether to stop or start a new turn.

Set `ToolChoice` to `ai.Auto`, `ai.Required`, `ai.None` or
`ai.Named("lookup")`. A reply that ignores the choice fails the turn.

## Stream, parse and probe

- `client.Stream(ctx, turn)` is an iterator over text followed by a final
  event with the `Response`. Unread text is coalesced. Breaking out of the
  loop cancels the request.
- `ai.Structured(ctx, client, turn, ai.Answer[T]{Schema: schema})` sends a
  turn without tools and returns its JSON answer as `T`. It rejects prose,
  truncation, refusals and repeated keys. Supply `Parse` to check ranges. Set
  `Prompt` for servers without native schema support.
- `ai.ParseCalls(reply.Message.Calls, tools)` decodes a whole batch with
  `ai.TypedTool` decoders before you act on any call. `ai.JSONTool[T]`
  builds a decoder that rejects unknown fields.
- `client.Probe(ctx, ai.ProbeOptions{Streaming: true, Tools: true})` sends
  small synthetic turns to [check what a model handles](../docs/evaluate.md):
  streaming, instructions, structured replies, tool choice, replay, recovery
  and context recall.

See the [runnable examples](example_test.go) for a tool round trip, a stream
and a structured answer. `go test -run Example` runs them offline.

## Choose a model

These follow the [catalog guide](../docs/catalog.md). None of them picks a
model for you. Only `ai.Discover` sends a credential, and only the one you
pass it.

- `ai.LoadCatalog(ctx, nil)` fetches models.dev. `ai.ParseCatalog(data)`
  validates a stored snapshot. A `Catalog` marshals back to its document.
- `catalog.Find("provider/model")` resolves one route. `catalog.List(filter)`
  returns the text models that meet your requirements, and
  `model.Unsupported(needs)` explains what a model lacks.
- `model.CostBreakdown(reply)` estimates the text-token cost in USD. It
  reports false when usage or a rate is unknown, which is not a free turn.
- `limits.Budget(need)` computes token headroom from counts you supply. A
  `Model` and a discovered model both carry `TokenLimits`.
- `ai.Discover(ctx, endpoint)` lists the models a server reports at an
  explicit API root, with any limits it advertises.

A nil pointer in these types means unknown, which is different from zero.

## Connect an account

The [account guide](../docs/accounts.md) describes each plan. Your application
stores what these return.

- `ai.OpenCodeGoUsage(ctx, ai.GoAccount{APIKey: key})` reads the rolling,
  weekly and monthly windows of an OpenCode Go subscription.
- `ai.BeginOpenRouter(ai.OpenRouterOptions{CallbackURL: url})` starts a PKCE
  sign-in. Open its `URL`, then pass `Finish` the address the browser
  returned to. Leave `CallbackURL` empty to accept a pasted code.
- The `github.com/arocomputer/ai/go/chatgpt` package signs in to a
  [ChatGPT plan](../docs/chatgpt.md) from an eligible local app.

```go
attempt, err := chatgpt.Begin(chatgpt.Options{App: "Reader", HostID: hostID})
if err != nil {
    return err
}
defer attempt.Close()
fmt.Println("Open", attempt.URL)
var address string
select {
case address = <-attempt.Callback:
case <-ctx.Done():
    return ctx.Err()
}
account, err := attempt.Finish(ctx, address)
```

`Finish` also accepts an address the user pasted. A `*chatgpt.CallbackError`
means the paste can be corrected and the attempt is still active. Store the
`Account`, whose JSON matches the TypeScript package. Call `chatgpt.Refresh`
under your own lock before `ExpiresAt` and save the result before using it,
because the refresh token rotates. `chatgpt.Models` lists what the account
may use and `chatgpt.Revoke` signs out. Pass the access token to
`ai.Connect` with `Provider: "chatgpt"` and your own `Namespace`.

## Handle a failure

A provider or transport failure is an `*ai.Error` with `Status`, `Code`,
`Message` and an optional `RetryAfter`. `Message` can quote the provider,
which can echo request content, so log `Status` and `Code` instead. Local transport failures use status 0
and codes such as `stream_interrupted`, `response_limit` and `idle_timeout`.
A stream that completes but breaks the turn contract has code `invalid_turn`.
`ai.Overflowed(err)` reports a conversation too long for the model. A
cancelled context returns the context's error.

Run `sh .github/ci/go.sh` from the repository root to check the
[portable fixtures](../fixtures/README.md) offline. It needs only Go. See
[contributing](../CONTRIBUTING.md#work-on-the-go-client) for fuzzing and benchmarks.

## Check a provider key

Call `credentials.Verify(ctx, provider, key)` from
`github.com/arocomputer/ai/go/credentials` before saving a key. It uses
HTTPS GET requests to fixed addresses, refuses redirects and stops after
15 seconds or your earlier context deadline. It never sends a prompt.

For `openai`, `anthropic`, `google`, `deepseek`, `xai` and `mistral`, the
model list must first deny an anonymous request, then return models for the
key. Restricted keys may lack model listing access. For `openrouter` the
check requests key usage. For `opencode-go` it checks the rolling, weekly
and monthly usage windows. A spent limit returns an error.

Use `errors.Is(err, credentials.ErrRejected)` to offer another attempt on 401.
Treat `credentials.ErrUnsupported` as unverified, including for a public list.
Success only confirms the checked operation. It cannot guarantee model access,
billing or tool support. The caller owns storage and retries.
