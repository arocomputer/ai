# Validate JSON

Turn a log line into a port number your UI can use. Give `parse` a schema
from a validation library such as Zod. Ai sends it to the model, checks the
answer against it and types the result. To try it without a key,
[test a failure offline](#test-a-failure-offline).

## Extract a port

Run `bun add zod` and save this as `port.mts` in [your project](install.md). Choose a model with
[native structured output](catalog.md#check-a-model) and set the
[OpenAI environment variables](first.md#stream-a-live-reply). The example
makes one billable request.

```ts
import { connect, user } from "@arocomputer/ai"
import { z } from "zod"

const ai = connect(`openai/${process.env.MODEL}`, { key: process.env.OPENAI_API_KEY! })

const { value, reply } = await ai.parse({
  messages: [user("Find the active port. Port 4173 busy. Listening on 4174.")],
  signal: AbortSignal.timeout(30_000),
  schema: z.object({ port: z.int().min(1).max(65535) }),
})

console.log(value.port)
if (reply.usage) console.log(reply.usage)
```

Run `bun port.mts` or `node port.mts`. Expect `4174`, followed by token
counts if the provider reports them. TypeScript knows `value.port` is a number.

The schema rejects `{"port":"4174"}` and `{"port":70000}`. A valid number
can still be the wrong port. Confirm it belongs to the user's project
before connecting to it.

## Choose a validator

Ai works with any library that supports [Standard JSON Schema](https://standardschema.dev/json-schema)
and depends on none of them. Current versions of Zod and ArkType work as they
are. For Valibot, wrap the schema with `toStandardJsonSchema` from
`@valibot/to-json-schema`.

Providers accept only part of JSON Schema:

- **OpenAI requires every field.** Use `.nullable()` instead of `.optional()`.
- **Claude rejects limits such as `minimum` and `maxLength`.** Ai moves them
  into the field's description, and your validator still enforces them.

To work without a library, pass plain JSON Schema with a `parse` function
that returns the value or throws. Ai sends that schema unchanged.

```ts
import type { Client } from "@arocomputer/ai"

export async function port(ai: Client, log: string) {
  const { value } = await ai.parse({
    messages: [{ role: "user", text: "Find the active port. " + log }],
    schema: {
      type: "object",
      properties: { port: { type: "integer" } },
      required: ["port"],
      additionalProperties: false,
    },
    parse(answer) {
      if (!answer || typeof answer !== "object" || !("port" in answer) ||
          typeof answer.port !== "number" || !Number.isInteger(answer.port))
        throw new Error("Expected a port")
      return answer.port
    },
  })
  return value
}
```

## Choose how to request JSON

The default `mode` is `"native"`. Ai requests strict JSON Schema on
Responses and Chat Completions, or `output_config.format` on Anthropic
Messages. Check [model support](catalog.md) first.

For a model that only follows text instructions, set `mode: "prompt"`.
Ai includes the schema in the instructions. Both modes reject incomplete
turns, tool calls, invalid JSON and duplicate keys before your validator
runs. A rejected answer throws an `AnswerError` whose message names the
fields that failed. Its `reply` still carries the text and its usage.

For a second example, [route a support ticket](../examples/triage.ts).
The app checks a proposed queue against a list and verifies the model's
quote against the original ticket.

## Test a failure offline

Run [structured.ts](../test/consumer/structured.ts) from the
[example checkout](first.md#run-the-example) with `bun test/consumer/structured.ts`.
It prints `4173`. Change the scripted reply to `{"port":70000}` and run it
again. Expect `Invalid port` from the local parser.

Use `generate({ schema, ... })` only if you intend to handle JSON decoding
and validation yourself.
