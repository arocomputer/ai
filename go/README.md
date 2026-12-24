# Ai for Go

Stream a reply, check a model's tool calls or decode its answer into a struct.
Ai's Go client needs only the standard library, and it behaves like the
[TypeScript](../ts/README.md) and [Rust](../rust/README.md) clients.

> [!IMPORTANT]
> **Ai is pre-1.0 and its API is still changing.** Any release can include
> breaking changes. Read the [changelog](../CHANGELOG.md) before you upgrade.

## Get started

You need Go 1.27 or newer.

```sh
go get aro.computer/ai
```

Start a [llama.cpp server](../docs/providers.md#local-servers) with the alias
`local`, save this as `main.go` and run `go run .`. Without a server,
[run it offline](../docs/first.md#run-it-offline).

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
	client, err := ai.Connect("llama.cpp/local", ai.Options{})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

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

Text is provisional until the last event brings the `Reply`. Breaking out of the
loop cancels the request.

## Guides

[The docs](../docs/README.md) show every example in Go, TypeScript and Rust.

| To do this | Use | Read |
| --- | --- | --- |
| Reach a provider or local server | `ai.Connect` | [Connect a provider](../docs/providers.md) |
| Wait for a whole reply | `client.Generate` | [Continue a conversation](../docs/usage.md) |
| Let the model call your code | `ai.JSONTool`, `ai.Decode` | [Call a tool](../docs/tools.md) |
| Get an answer as a struct | `client.Parse` | [Validate JSON](../docs/structured.md) |
| Set deadlines and retries | `Timeout`, `Retries` | [Set limits and retries](../docs/limits.md) |
| Read a failure | `*ai.Error` | [Troubleshoot a request](../docs/errors.md) |
| Check what a model can do | `client.Probe` | [Probe a model](../docs/evaluate.md) |

| Package | What it has |
| --- | --- |
| `aro.computer/ai/test` | [Scripted replies](../docs/testing.md) for your tests |
| `aro.computer/ai/models` | [The model catalog, costs, token budgets and discovery](../docs/catalog.md) |
| `aro.computer/ai/credentials` | [Key checks](../docs/accounts.md#check-a-key-before-saving-it) that send no prompt |
| `aro.computer/ai/opencode` | [OpenCode Go usage](../docs/accounts.md#use-opencode-go) |
| `aro.computer/ai/openrouter` | [OpenRouter sign-in](../docs/accounts.md#sign-in-with-openrouter) |
| `aro.computer/ai/chatgpt` | [ChatGPT sign-in](../docs/chatgpt.md) |

See [every exported type](https://pkg.go.dev/aro.computer/ai) and the
[runnable examples](example_test.go). To change the client, read
[contributing](../.github/CONTRIBUTING.md#work-on-the-go-client).
