# Validate JSON

Turn a log line into a port number your UI can use. Give `structured` a
JSON Schema for the model and a parser that checks the result in your app.
To try the parser without a key, [test a failure offline](#test-a-failure-offline).

## Extract a port

Save this as `port.mts` in [your project](install.md). Choose a model with
[native structured output](catalog.md#check-a-model) and set the
[OpenAI environment variables](first.md#stream-a-live-reply). The example
makes one billable request.

```ts
import { connect } from "@arocomputer/ai"

const ai = connect({
  provider: "openai",
  model: process.env.MODEL!,
  apiKey: process.env.OPENAI_API_KEY!,
})

const { value, response } = await ai.structured({
  messages: [{
    role: "user",
    text: "Find the active port. Port 4173 busy. Listening on 4174.",
  }],
  signal: AbortSignal.timeout(30_000),
  schema: {
    type: "object",
    properties: { port: { type: "integer" } },
    required: ["port"],
    additionalProperties: false,
  },
  parse(answer) {
    if (!answer || typeof answer !== "object" || !("port" in answer))
      throw new Error("Missing port")
    const { port } = answer
    if (Object.keys(answer).length !== 1 ||
        typeof port !== "number" || !Number.isInteger(port) ||
        port < 1 || port > 65535)
      throw new Error("Invalid port")
    return port
  },
})

console.log(value)
if (response.usageKnown) console.log(response.usage)
```

Run `bun port.mts` or `node port.mts`. Expect `4174`, followed by token
counts if the provider reports them. For `{"port":4174}`, TypeScript
infers `value` as a number.

The parser rejects `{"port":"4174"}` and `{"port":70000}`. A valid number
can still be the wrong port. Confirm it belongs to the user's project
before connecting to it.

## Choose how to request JSON

The default `mode` is `"native"`. Ai requests strict JSON Schema on
Responses and Chat Completions, or `output_config.format` on Anthropic
Messages. Check [model support](catalog.md) first.

For a model that only follows text instructions, set `mode: "prompt"`.
Ai includes the schema in the instructions. Both modes reject incomplete
turns, tool calls and invalid JSON before calling `parse`. The current
source build also rejects duplicate keys in any object, including keys
written with equivalent Unicode escapes. Throw from `parse` whenever a
value violates your application's rules. A rejected answer throws an
`AnswerError` whose `response` still carries the reply and its usage.

For a second example, [route a support ticket](../examples/triage.ts).
The app checks a proposed queue against a list and verifies the model's
quote against the original ticket.

## Test a failure offline

Run [structured.ts](../test/consumer/structured.ts) from the
[example checkout](first.md#run-the-example) with `bun test/consumer/structured.ts`.
It prints `4173`. Change the scripted reply to `{"port":70000}` and run it
again. Expect `Invalid port` from the local parser.

Use `complete({ schema, ... })` only if you intend to handle JSON decoding
and validation yourself.
