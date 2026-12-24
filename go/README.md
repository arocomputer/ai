<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/arocomputer/ai/dev/.github/brand/light.svg">
    <img src="https://raw.githubusercontent.com/arocomputer/ai/dev/.github/brand/dark.svg" width="96" alt="Ai">
  </picture>
</p>

<p align="center"><strong>The building blocks for AI.</strong></p>

<p align="center">
  <a href="../docs/README.md">Docs</a> ·
  <a href="example_test.go">Examples</a> ·
  <a href="https://pkg.go.dev/aro.computer/ai">pkg.go.dev</a> ·
  <a href="../ts/README.md">TypeScript</a> ·
  <a href="../rust/README.md">Rust</a> ·
  <a href="../CHANGELOG.md">Changelog</a>
</p>


Ai is a toolkit for building AI-powered software in Go. Stream a reply, let a
model request data from your app through tools, or decode an answer into a
struct.

Use the same interface with OpenAI, Anthropic and compatible local servers.
Your app keeps the conversation and decides which tools can run.

**Go 1.27+** · **Only the standard library** · **Apache 2.0**

> [!IMPORTANT]
> **Ai is pre-1.0 and its API is still changing.** Any release can include
> breaking changes. Pin an exact version, and read the
> [changelog](../CHANGELOG.md) before you upgrade.

## Get started

```sh
go get aro.computer/ai
```

To try Ai without a key, [run it offline](../docs/first.md#run-it-offline).

## Stream a reply

A preview server started on a different port. Give the model the log and
stream a short explanation to the developer.

Save this as `main.go` and set `MODEL` and `OPENAI_API_KEY` in your
environment. Run `go run .` to make one billable request.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"aro.computer/ai"
)

func main() {
	client, err := ai.Connect("openai/"+os.Getenv("MODEL"), ai.Options{Key: os.Getenv("OPENAI_API_KEY")})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	turn := ai.Turn{
		Instructions: "Explain the log in one sentence. Include the URL.",
		Messages:     []ai.Message{ai.User("Port 4173 in use. Listening at http://localhost:4174")},
	}
	for event, err := range client.Stream(ctx, turn) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Print(event.Text)
		if reply := event.Reply; reply != nil {
			fmt.Println()
			if reply.Outcome != ai.OutcomeText {
				log.Fatal(reply.Outcome)
			}
			if reply.Usage != nil {
				fmt.Printf("%+v\n", *reply.Usage)
			}
		}
	}
}
```

Here's one possible reply.

> Port 4173 was busy, so your preview is running at `http://localhost:4174`.

Text is provisional until the last event brings the `Reply`. Breaking out of the
loop cancels the request.

## Get a typed answer

Your app needs the port itself, not a sentence about it. Pass `Parse` a schema and
a struct. Ai sends the schema to the model, checks the answer and decodes it.

```go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"aro.computer/ai"
)

type preview struct {
	Port int `json:"port"`
}

func main() {
	client, err := ai.Connect("openai/"+os.Getenv("MODEL"), ai.Options{Key: os.Getenv("OPENAI_API_KEY")})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	value, _, err := client.Parse(ctx, ai.Turn{
		Messages: []ai.Message{ai.User("Port 4173 in use. Listening at http://localhost:4174")},
	}, ai.JSON[preview]{Schema: json.RawMessage(`{"type":"object","properties":{"port":{"type":"integer"}},"required":["port"],"additionalProperties":false}`)})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(value.Port)
}
```

Expect `4174`, as a number.

## Build on it

The same code works with Claude, Gemini, OpenRouter, Ollama, llama.cpp, Azure
and Bedrock. [Change the provider](../docs/providers.md) and its key, or
[connect a subscription](../docs/accounts.md).

| What your app needs | Where to start |
| --- | --- |
| A follow-up question with the same context | [Keep a conversation](../docs/usage.md) |
| The actual port when the log is missing | [Give the model a tool](../docs/tools.md) |
| A validated port number for your UI | [Parse a structured answer](../docs/structured.md) |
| Tests that run without a key or network | [Script the model](../docs/testing.md) |
| A model that supports your tools and budget | [Check capabilities and costs](../docs/catalog.md) |
| Evidence from your own server | [Probe a model](../docs/evaluate.md) |
| A deadline, a retry policy and time to first text | [Handle slow or failed requests](../docs/limits.md) |

## Packages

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
