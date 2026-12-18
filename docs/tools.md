# Call a tool

When a user asks for the preview port and there’s no log, offer a tool
called `preview_port`. The model asks for the port. Your app decides whether
to answer and sends the result back with the call ID.

## Try the exchange offline

[Run the scripted example](first.md#run-the-example) to see both turns
without a key. In [tools.ts](../test/consumer/tools.ts), the first response
contains a call with ID `p1`, name `preview_port` and arguments `"{}"`.
The app sends `"4173"` back with ID `p1` so the model can match request
and result.

## Offer one tool

This example uses named tool choice from the current source build.
Save it as `tools.mts` in [your project](install.md). Choose a model with
[tool support](catalog.md#check-a-model) and set the
[OpenAI environment variables](first.md#stream-a-live-reply). The example
makes up to two billable requests.

```ts
import { connect, type Message } from "@arocomputer/ai"

const ai = connect({
  provider: "openai",
  model: process.env.MODEL!,
  apiKey: process.env.OPENAI_API_KEY!,
})
const preview = { port: 4173 }
const messages: Message[] = [
  { role: "user", text: "Use preview_port to find my preview port." },
]
const tools = [{
  name: "preview_port",
  description: "Read the current preview port for this project.",
  parameters: { type: "object", properties: {}, additionalProperties: false },
}]
const signal = AbortSignal.timeout(30_000)
const first = await ai.complete({ messages, tools, toolChoice: { name: "preview_port" }, signal })
if (first.outcome !== "tools" || first.message.calls.length !== 1)
  throw new Error("Expected exactly one tool call")

const [call] = first.message.calls
if (call.name !== "preview_port" || Object.keys(JSON.parse(call.arguments)).length)
  throw new Error("Unexpected tool or arguments")

messages.push(first.message, {
  role: "tool",
  id: call.id,
  name: call.name,
  output: String(preview.port),
})

const next = await ai.complete({ messages, tools, toolChoice: "none", signal })
if (next.outcome !== "text") throw new Error("Expected a final answer")
console.log(next.message.text)
```

Run `bun tools.mts` or `node tools.mts`. Expect a reply mentioning `4173`.
Replace `preview.port` with the port your app gets from its preview manager.

The example accepts one tool call followed by a text answer. If the model
answers immediately or requests another call, the example stops with an
error. Both requests share a 30-second deadline.

## Choose a tool

Set `toolChoice` for each turn of `complete` or `stream` in the current
source build. For a reviewer that must read a file or submit a report, use
`"required"`. When it is time to present the answer, switch to `"none"`.

| Choice | Allowed on a completed turn |
| --- | --- |
| `"auto"` | Text or calls to any offered tool |
| `"required"` | One or more calls to offered tools |
| `{ name: "preview_port" }` | Exactly one call to that tool |
| `"none"` | No calls |

Omit the field to keep the provider default and check tool names yourself.
With an explicit choice, Ai rejects a completed reply that violates the
choice with `invalid_turn`. A refusal, pause or truncation keeps its own
outcome and exposes no calls. Always check the outcome before running a tool.

Give every tool a unique name. Required and named choices need matching
definitions. When you enable manual extended thinking, the Messages API
allows only automatic or disabled tool use.

For a named choice on the Responses API, Ai offers only the selected
function and requires a call when you use a namespace or the `llama.cpp`
preset. A server may reject a choice it doesn’t support. Ai never retries
with a weaker choice.

## Parse a typed batch

In the current source build, define a parser alongside the schema. The
schema tells the model what to send. Your synchronous parser checks the
actual value and determines the TypeScript type of `args`.

```ts
import { tool, parseCalls, type Call } from "@arocomputer/ai"

const lookup = tool({
  name: "preview_port",
  description: "Read a project’s preview port.",
  parameters: {
    type: "object",
    properties: { project: { type: "string" } },
    required: ["project"],
    additionalProperties: false,
  },
  parse(value) {
    if (!value || typeof value !== "object" || Object.keys(value).length !== 1 ||
        !("project" in value) || typeof value.project !== "string" || !value.project.trim())
      throw new Error("Expected a project name")
    return value.project
  },
})

export function projects(calls: Call[]) {
  return parseCalls(calls, [lookup]).map(call => call.args)
}
```

Pass `tools: [lookup]` to `complete`. For a tools outcome, pass
`turn.message.calls` to `projects`. The result is a string array.
`parseCalls` throws on duplicate JSON keys, duplicate call IDs, unknown
tools or parser errors. Keep parsers free of side effects. Authorize each
project before running any tool. The [offline example](../test/consumer/tools.ts)
uses the same helpers with a tool that takes no arguments.
The [order lookup example](../examples/orders.ts) shows how to restrict
a model to the requested record and keep the original status visible.

## Decide what can run

Ai checks the entire batch for valid identities, unique call IDs and
JSON object arguments. Your app checks the tool name, argument schema,
project access and permissions. In the example, the only allowed tool
takes an empty object and reads a value already available to the caller.

If you accept multiple calls, validate them all before performing any
action. Ask for approval where needed. Append the original assistant
message once and a result for each call with its matching ID and name.
Bound the number of turns and the time the exchange can take.

Each request includes the history you pass in. For long sessions, keep large
compiler logs in your app and return a short diagnostic with the relevant
file and line. When you summarize older turns, keep each remaining call
together with its result. Track `requestBytes` in `onDiagnostics` to see
how much history you send.

Only act on completed calls. A partial stream can fail or end in a
[truncated response](usage.md#read-the-outcome).
