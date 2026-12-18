# Stream a Responses turn in Go

This experimental module uses the Go standard library. It supports the
Responses protocol only. For Chat Completions, Anthropic Messages, account
sign-in, catalog access and probes, use the [TypeScript client](../README.md).
The application owns history, validation, authorization and tool execution.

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
    client := ai.Client{
        BaseURL: "http://127.0.0.1:8080/v1", Model: "local", LlamaCPP: true,
    }
    turn := ai.Turn{
        Messages: []ai.Message{{Role: "user", Text: "What is a mutex?"}},
        MaxOutput: 256,
        OnText: func(delta string) { fmt.Print(delta) },
    }
    reply, err := client.Complete(ctx, turn)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println("\nOutcome", reply.Outcome)
}
```

Use a trusted HTTPS API root for remote credentials. Supply `APIKey` explicitly.
The client appends `/responses`, disables redirects and makes no application
retries. A custom `HTTPClient` replaces the default 90-second timeout.
Requests have an 8 MiB encoded limit, responses 16 MiB and SSE events 2 MiB.

## Continue a tool turn

Treat `OnText` as provisional. Wait for a successful return before using
`reply.Message`. A missing `Usage` means the server omitted token counts.

- For `text`, use the final message. If you supplied `Schema`, validate the
  answer in your application.
- For `tools`, check the entire batch against your allowlist, schema and
  permissions before using the raw JSON arguments. Append the returned
  message unchanged, then one `ai.Message{Role: "tool", ID: call.ID,
  Output: result}` per call. Send the updated history in the next turn.
  Keep native replay data with the same provider.
- For `refused` or `truncated`, the client withholds tool calls and native
  replay data. Decide whether to stop or start a new turn.

Use `ToolName` to require a single named call. With `LlamaCPP` enabled, Ai
offers only that function and requires a call. Alternatively use `ToolChoice`
with `auto`, `required` or `none`.

Run `npm run go` from the repository root or `go vet ./... && go test -race ./...`
here to check the [portable fixtures](../test/fixtures/README.md) offline.
