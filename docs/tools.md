# Call a tool

A tool lets the model ask your app for something it doesn't know. The model
proposes a call with a name and arguments. Your app decides whether to run it, then
sends the result back with the same call ID. To see an exchange without a key,
[script a tool call](testing.md#script-a-tool-call).

## Offer one tool

Save this as `tools.mts` or `main.go` in [your project](install.md). Choose a model with
[tool support](catalog.md#check-a-model) and set the
[OpenAI environment variables](first.md#stream-a-live-reply). The example
makes up to two billable requests.

```ts
import { answer, connect, user, type Message } from "@arocomputer/ai"

const ai = connect(`openai/${process.env.MODEL}`, { key: process.env.OPENAI_API_KEY! })
const preview = { port: 4173 }
const messages: Message[] = [user("Use preview_port to find my preview port.")]
const tools = [{
  name: "preview_port",
  description: "Read the current preview port for this project.",
  schema: { type: "object", properties: {}, additionalProperties: false },
}]
const signal = AbortSignal.timeout(30_000)
const first = await ai.generate({ messages, tools, choice: { name: "preview_port" }, signal })
if (first.outcome !== "tools" || first.calls.length !== 1)
  throw new Error("Expected exactly one tool call")

const call = first.calls[0]!
if (call.name !== "preview_port" || Object.keys(JSON.parse(call.arguments)).length)
  throw new Error("Unexpected tool or arguments")

messages.push(first.message, answer(call, String(preview.port)))

const next = await ai.generate({ messages, tools, choice: "none", signal })
if (next.outcome !== "text") throw new Error("Expected a final answer")
console.log(next.text)
```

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

func main() {
	client, err := ai.Connect("openai/"+os.Getenv("MODEL"), ai.Options{Key: os.Getenv("OPENAI_API_KEY")})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	port := 4173
	messages := []ai.Message{ai.User("Use preview_port to find my preview port.")}
	tools := []ai.Tool{{
		Name:        "preview_port",
		Description: "Read the current preview port for this project.",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}}
	first, err := client.Generate(ctx, ai.Turn{Messages: messages, Tools: tools, Choice: ai.Named("preview_port")})
	if err != nil {
		log.Fatal(err)
	}
	if first.Outcome != ai.OutcomeTools || len(first.Calls) != 1 {
		log.Fatal("Expected exactly one tool call")
	}

	call := first.Calls[0]
	var arguments map[string]any
	if err := json.Unmarshal([]byte(call.Arguments), &arguments); err != nil {
		log.Fatal(err)
	}
	if call.Name != "preview_port" || len(arguments) != 0 {
		log.Fatal("Unexpected tool or arguments")
	}

	messages = append(messages, first.Message, ai.Answer(call, fmt.Sprint(port)))

	next, err := client.Generate(ctx, ai.Turn{Messages: messages, Tools: tools, Choice: ai.None})
	if err != nil {
		log.Fatal(err)
	}
	if next.Outcome != ai.OutcomeText {
		log.Fatal("Expected a final answer")
	}
	fmt.Println(next.Text)
}
```

Run `bun tools.mts`, `node tools.mts` or `go run .`. Expect a reply mentioning `4173`.
In your own app, replace the fixed port with the value your tool looks up.

The example accepts one tool call followed by a text answer. If the model
answers immediately or requests another call, the example stops with an
error. Both requests share a 30-second deadline.

## Choose a tool

Set `choice` for each turn of `generate` or `stream`. For a reviewer that must read a file or submit a report, use
`"required"`. Switch to `"none"` for the final answer.

| Choice | Allowed on a completed turn |
| --- | --- |
| `"auto"` | Text or calls to any offered tool |
| `"required"` | One or more calls to offered tools |
| `{ name: "preview_port" }` | Exactly one call to that tool |
| `"none"` | No calls |

In Go, these are `ai.Auto`, `ai.Required`, `ai.Named("preview_port")` and `ai.None`.

Omit the field to keep the provider default and check tool names yourself.
If a completed reply violates an explicit choice, Ai rejects it with
`invalid_turn`. A refusal, pause or truncation keeps its own outcome and
exposes no calls. Always check the outcome before running a tool.

Give every tool a unique name. Required and named choices need matching
definitions. Some Claude models reject a required or named choice. Others
answer it without thinking first.

For a named choice on the Responses API, Ai offers only the selected
function and requires a call when you use a namespace or the `llama.cpp`
preset. A server may reject a choice it doesn't support. Ai never retries
with a weaker choice.

## Parse a typed batch

Wrap a tool in `tool`, or `ai.JSONTool` in Go, to have its arguments checked and
typed. In TypeScript, with a schema from [Zod or a similar library](structured.md#choose-a-validator), one
definition tells the model what to send, checks what came back and gives
`args` its type. The TypeScript example needs `bun add zod`.

```ts
import { decode, tool, type Call } from "@arocomputer/ai"
import { z } from "zod"

const lookup = tool({
  name: "preview_port",
  description: "Read a project's preview port.",
  schema: z.object({ project: z.string().min(1) }),
})

export function projects(calls: Call[]) {
  return decode(calls, [lookup]).map(call => call.args.project)
}
```

```go
package preview

import (
	"encoding/json"

	"aro.computer/ai"
)

type lookup struct {
	Project string `json:"project"`
}

// Lookup checks that a call's arguments decode into a lookup.
var Lookup = ai.JSONTool[lookup](ai.Tool{
	Name:        "preview_port",
	Description: "Read a project's preview port.",
	Schema:      json.RawMessage(`{"type":"object","properties":{"project":{"type":"string"}},"required":["project"]}`),
})

func Projects(calls []ai.Call) ([]string, error) {
	parsed, err := ai.Decode(calls, []ai.Tool{Lookup})
	if err != nil {
		return nil, err
	}
	var projects []string
	for _, call := range parsed {
		projects = append(projects, call.Args.(lookup).Project)
	}
	return projects, nil
}
```

Offer `lookup` in `tools`. For a tools outcome, pass `reply.calls` to `projects`.
`decode` fails on duplicate JSON keys, duplicate call IDs, unknown
tools or arguments that don't match. Validation must be synchronous and
free of side effects. Authorize each project before running any tool.

With plain JSON Schema in TypeScript, add a `parse` function that returns the
arguments or throws. In Go, `JSONTool` decodes into your struct and rejects unknown
fields, but a missing field keeps its zero value. Set `Parse` on the tool to check
more than that.
The [order lookup example](../examples/orders.ts) shows how to restrict
a model to the requested record and keep the original status visible.

## Decide what can run

Ai checks the entire batch for valid identities, unique call IDs and
JSON object arguments. JavaScript rounds whole numbers above 2^53, so if your
TypeScript app takes longer IDs, describe them as strings. Your app checks the tool name, argument schema,
project access and permissions. In the example, the only allowed tool
takes an empty object and reads a value already available to the caller.

If you accept multiple calls, validate them all before performing any
action. Ask for approval where needed. Append the original assistant
message once and a result for each call with its matching ID and name.
Limit the number of turns and the time the exchange can take.

Each request includes the history you pass in. For long sessions, keep large
compiler logs in your app and return a short diagnostic with the relevant
file and line. When you summarize older turns, keep each remaining call
together with its result. Track `sent` in `onStats` to see
how much history you send.

Only act on completed calls. A partial stream can fail or end in a
[truncated response](usage.md#read-the-outcome).
