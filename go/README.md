# Stream a model turn in Go

Ai's Go client uses only the Go standard library and needs no Node process.
The Go and [TypeScript clients](../README.md) follow the same
[turn contract](../fixtures/README.md) for Responses, Chat Completions and
Anthropic Messages.

> [!IMPORTANT]
> **Ai is pre-1.0 and its API is still changing.** Any release can include
> breaking changes. Pin an exact version, and read the
> [changelog](../CHANGELOG.md) before you upgrade.

## Try a local model

Start a [llama.cpp server](../docs/providers.md#local-servers) with the alias
`local`. In a separate Go 1.27 or newer project, add the module.

```sh
go mod init example.org/demo
go get aro.computer/ai
```

Save this as `main.go` and run `go run .`.

```go
package main

import (
    "context"
    "fmt"
    "log"
    "time"

    "aro.computer/ai"
)

func main() {
    ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
    defer cancel()
    client, err := ai.Connect("llama.cpp/local", ai.Options{})
    if err != nil {
        log.Fatal(err)
    }
    turn := ai.Turn{Messages: []ai.Message{ai.User("What is a mutex?")}, MaxTokens: 256}
    for event, err := range client.Stream(ctx, turn) {
        if err != nil {
            log.Fatal(err)
        }
        fmt.Print(event.Text)
        if event.Reply != nil {
            fmt.Println("\nOutcome", event.Reply.Outcome)
        }
    }
}
```

## Connect to a provider

`ai.Connect("provider/model", options)` works like the TypeScript `connect`, and the
[provider guide](../docs/providers.md) applies to both.

| Provider | Default protocol |
| --- | --- |
| `openai`, `azure` | Responses |
| `anthropic` | Messages |
| `google`, `openrouter`, `opencode-go`, `ollama`, `ollama-cloud`, `llama.cpp`, `amazon-bedrock`, `custom` | Chat Completions |

Set `Protocol` to `ai.ProtocolResponses`, `ai.ProtocolChat` or
`ai.ProtocolAnthropic` for `custom`, `llama.cpp`, `openai`, `anthropic` and
`opencode-go`. `custom`, `azure` and `amazon-bedrock` need a `BaseURL`.
`opencode-go` needs your application's name in `App` and a `Session` on every turn.

Set `Key` or use `KeyFunc` to supply a token per request. After an HTTP
401, Ai calls `KeyFunc` once to renew the token. Leave both empty for your own
server without authentication. Hosted providers need one of them.

Remote credentials need HTTPS. Plain HTTP works for `localhost` or a
loopback address, or without a key. Most named providers accept only their
public address. `custom`, `llama.cpp`, `openai` and `anthropic` send the key
to the `BaseURL` you set. Use only a server you trust with that key.
Ai never follows redirects. `HTTPClient` replaces the default client.
Its transport must honor request cancellation.

There is no default timeout. Limit each turn with the context or
`Timeout: ai.Timeout{Total: ..., FirstByte: ..., Idle: ...}`. `Retries` is off by default. Ai never
retries a turn once it has delivered text.

Requests have an 8 MiB encoded limit, responses 16 MiB, SSE events 2 MiB and
error bodies 64 KiB. Change them with `Limits`.

## Continue a tool turn

Your app keeps the history, validates and authorizes tool calls and runs
approved tools. Treat streamed text as provisional. Wait for the `Reply` before
using its `Message` or `Calls`. `reply.Usage` is nil when the server omitted
token counts.

- For `text`, use the final message. If you supplied `Schema`, validate the
  answer in your application.
- For `tools`, check the entire batch against your allowlist, schema and
  permissions before using the raw JSON arguments. Append the returned
  message unchanged, then one `ai.Answer(call, output)` per call. Send the updated history in the next turn.
  Keep `Message.Native` with the same provider.
- For `refused`, `truncated` or `paused`, the client withholds tool calls,
  and `reply.Stop` holds the provider's reason. Only a paused turn with no pending
  call keeps its native replay data. Decide whether to stop or start a new turn.

Set `Choice` to `ai.Auto`, `ai.Required`, `ai.None` or
`ai.Named("lookup")`. A completed reply that ignores the choice fails the turn.

## Stream, parse and probe

- `client.Stream(ctx, turn)` is an iterator over text followed by a final
  event with the `Reply`. `client.Generate(ctx, turn)` waits for the same reply. Ai combines unread text into one event. Breaking
  out of the loop cancels the request.
- `client.Parse(ctx, turn, ai.JSON[T]{Schema: schema})` sends a
  turn without tools and returns its JSON answer as `T`. It rejects prose,
  truncation, refusals and repeated keys. Supply `Parse` to check ranges. Set
  `Prompt` for servers without native schema support.
- `ai.Decode(reply.Calls, turn.Tools)` checks a whole batch with each tool's
  `Parse` before you act on any call. `ai.JSONTool[T](tool)` sets a `Parse`
  that decodes into `T` and rejects unknown fields.
- `client.Probe(ctx, ai.ProbeOptions{Streaming: true, Tools: true})` sends
  small synthetic turns to check streaming and tool choice.
  [Other checks](../docs/evaluate.md) cover instructions, structured replies,
  replay, recovery and context recall.

See the [runnable examples](example_test.go) for a tool round trip, a stream
and a structured answer. `go test -run Example` runs them offline.

## Test without a model

`aitest.Script` answers a client offline with the replies you choose, in any
protocol. `model.Requests()` returns what your code sent.

```go
model := aitest.Script(
    aitest.Reply{Calls: []ai.Call{{Name: "preview_port"}}},
    aitest.Reply{Text: "It's on port 4173."},
)
client, err := ai.Connect("openai/test", ai.Options{Key: "test", HTTPClient: model.Client()})
```

Set `Outcome` to `ai.OutcomeRefused` or `ai.OutcomeTruncated` for an unfinished
reply, or `Status` for an HTTP error. [The testing guide](../docs/testing.md)
covers the details.

## Choose a model

The [catalog guide](../docs/catalog.md) explains how to compare models.
You choose which one to use.
Import `aro.computer/ai/models`. Only `models.Discover` sends a credential, and only the one you pass it.

- `models.Load(ctx, nil)` fetches models.dev. `models.Parse(data)`
  validates a stored snapshot. A `Catalog` marshals back to its document.
- `catalog.Find("provider/model")` resolves one route. `catalog.List(filter)`
  returns the text models that meet your requirements, and
  `model.Unsupported(needs)` explains what a model lacks.
- `model.Cost(reply)` estimates the text-token cost in USD. It
  reports false when usage or a rate is unknown, which is not a free turn.
- `limits.Budget(need)` computes token headroom from counts you supply. A
  `Model` and a discovered model both carry `TokenLimits`.
- `models.Discover(ctx, endpoint)` lists the models a server reports at an
  explicit API root, with any limits it advertises.

A nil pointer in these types means unknown, which is different from zero.

## Connect an account

The [account guide](../docs/accounts.md) describes each plan. Your application
stores the results of these calls.

- `opencode.Usage(ctx, opencode.Account{Key: key})` reads the rolling,
  weekly and monthly windows of an OpenCode Go subscription.
- `openrouter.Begin(openrouter.Options{CallbackURL: url})` starts a PKCE
  sign-in. Open its `URL`, then pass `Finish` the address the browser
  returned to. Leave `CallbackURL` empty to accept a pasted code.
- The `aro.computer/ai/chatgpt` package signs in to a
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
means the attempt is still active and the user can correct the address.
Store the `Account`, whose JSON matches the TypeScript package. Call
`chatgpt.Refresh` under your own lock before `ExpiresAt`. The refresh token
rotates, so save the result before using it. `chatgpt.Models` lists the
models the account can use. `chatgpt.Revoke` signs out. Give these calls a
context from `chatgpt.WithHTTPClient` to replace Go's default client. Pass the
access token as `Key` to `ai.Connect("chatgpt/MODEL", ...)` with your own `Namespace`.

## Handle a failure

A provider or transport failure is an `*ai.Error` with `Status`, `Code`,
`Message`, `Detail` and an optional `Wait`. `Message` is safe to log.
`Detail` is the provider's own explanation and can repeat the prompt. Local
transport failures use status 0 and codes such as `stream_interrupted`,
`response_limit` and `idle_timeout`.
A stream that completes but breaks the turn contract has code `invalid_turn`.
`ai.Overflowed(err)` reports a conversation too long for the model. A
cancelled context returns the context's error.

Run `sh .github/ci/go.sh` from the repository root to check the
[portable fixtures](../fixtures/README.md) both clients share. This offline
check needs only Go. See
[contributing](../CONTRIBUTING.md#work-on-the-go-client) for fuzzing and benchmarks.

## Check a provider key

Call `credentials.Verify(ctx, provider, key)` from
`aro.computer/ai/credentials` before saving a key. It uses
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
