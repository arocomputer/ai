// Exercise Standard Schema support with Zod and with small schemas written to the specification.
import assert from "node:assert/strict"
import { test } from "node:test"
import { runInNewContext } from "node:vm"
import { z } from "zod"
import { AnswerError, connect, decode, tool, type Protocol } from "../ts/index.ts"
import type { Schema } from "../ts/schema.ts"
import { script } from "../ts/script.ts"
import { stream } from "./stream.ts"

const messages = [{ role: "user" as const, text: "hello" }]
const call = (args: string) => ({ id: "one", name: "lookup", arguments: args })

/** A client whose model always answers with one text, and the last body it was sent. */
function scripted(text: string) {
  const sent: { body?: any } = {}
  const client = connect("custom/m", {
    baseURL: "https://example.invalid/v1",
    key: "",
    fetch: async (_, init) => {
      sent.body = JSON.parse(String(init.body))
      return stream({ choices: [{ delta: { content: text }, finish_reason: "stop" }] })
    },
  })
  return { client, sent }
}

test("a Zod tool sends JSON Schema and decodes typed, transformed arguments", () => {
  const lookup = tool({
    name: "lookup",
    description: "Look up a port",
    schema: z.object({ service: z.string().transform((name) => name.length), port: z.number().optional() }),
  })
  assert.deepEqual(lookup.schema, {
    type: "object",
    properties: { service: { type: "string" }, port: { type: "number" } },
    required: ["service"],
  })
  const [{ args }] = decode([call('{"service":"web"}')], [lookup])
  const length: number = args.service
  assert.equal(length, 3)
  assert.throws(() => decode([call('{"service":"web","port":"x"}')], [lookup]), /^Error: port: /)
})

test("parse closes the objects a strict schema needs closed and returns the validated value", async () => {
  const { client, sent } = scripted('{"ports":[{"name":"web","port":4173}],"extra":{"a":1}}')
  const schema = z.object({
    ports: z.array(z.object({ name: z.string(), port: z.number() })),
    extra: z.looseObject({}),
  })
  const { value } = await client.parse({ messages, schema })
  const port: number = value.ports[0].port
  assert.equal(port, 4173)
  const { schema: wire, strict } = sent.body.response_format.json_schema
  assert.equal(strict, true)
  assert.equal(wire.$schema, undefined)
  assert.equal(wire.additionalProperties, false)
  assert.equal(wire.properties.ports.items.additionalProperties, false)
  assert.deepEqual(wire.properties.extra.additionalProperties, {})
  await client.parse({ messages, schema, mode: "prompt" })
  assert.equal(sent.body.response_format, undefined)
  assert.match(sent.body.messages[0].content, /Return only JSON matching \{"type":"object"/)
})

test("Claude gets limits it would reject as descriptions, and the validator still enforces them", async () => {
  let body: any
  let text = '{"port":70000,"id":1,"kind":{"type":"a"}}'
  const client = connect("anthropic/m", {
    key: "k",
    fetch: async (_, init) => {
      body = JSON.parse(String(init.body))
      return stream(
        { type: "content_block_start", index: 0, content_block: { type: "text", text } },
        { type: "content_block_stop", index: 0 },
        { type: "message_delta", delta: { stop_reason: "end_turn" } },
        { type: "message_stop" },
      )
    },
  })
  const schema = z.object({
    port: z.int().min(1).max(65535).describe("The open port"),
    id: z.int(),
    kind: z.discriminatedUnion("type", [z.object({ type: z.literal("a") }), z.object({ type: z.literal("b") })]),
  })
  await assert.rejects(client.parse({ messages, schema }), /^AnswerError: port: /)
  const { port, id, kind } = body.output_config.format.schema.properties
  assert.deepEqual(port, { type: "integer", description: "The open port {minimum: 1, maximum: 65535}" })
  assert.deepEqual(id, { type: "integer" })
  assert.equal(kind.oneOf, undefined)
  assert.deepEqual(kind.anyOf.map((option: any) => option.additionalProperties), [false, false])
  text = text.replace("70000", "4173")
  assert.equal((await client.parse({ messages, schema })).value.port, 4173)
})
test("an answer that fails its schema names the field and keeps the reply", async () => {
  const { client } = scripted('{"ports":[{"port":"4173"}]}')
  await assert.rejects(
    client.parse({ messages, schema: z.object({ ports: z.array(z.object({ port: z.number() })) }) }),
    (error: unknown) =>
      error instanceof AnswerError && error.message.startsWith("ports.0.port: ") && error.reply.text.includes("4173"),
  )
})

test("an asynchronous schema validates an answer but not a tool call", async () => {
  const schema = {
    "~standard": {
      validate: async (value: unknown) => ({ value: Object.keys(value as object) }),
      jsonSchema: { input: () => ({ type: "object" }) },
    },
  }
  const { client } = scripted('{"port":4173}')
  const { value } = await client.parse({ messages, schema })
  const keys: string[] = value
  assert.deepEqual(keys, ["port"])
  const lookup = tool({ name: "lookup", description: "", schema })
  assert.throws(() => decode([call("{}")], [lookup]), /synchronous/)
})

test("a validator from another JavaScript context still rejects an answer", async () => {
  const validate = runInNewContext(`async () => ({ issues: [{ message: "Wrong port" }] })`)
  const schema: Schema<object> = { "~standard": { validate, jsonSchema: { input: () => ({ type: "object" }) } } }
  const ai = connect("openai/test", { key: "k", fetch: script("{}") })
  await assert.rejects(ai.parse({ messages: [], schema }), { name: "AnswerError", message: "Wrong port" })
})
test("a validator that can't describe itself, or a JSON Schema without a parser, fails before sending", async () => {
  const { client, sent } = scripted("{}")
  const silent = { "~standard": { validate: (value: unknown) => ({ value }) } }
  assert.throws(() => tool({ name: "lookup", description: "", schema: silent as never }), /describe itself/)
  await assert.rejects(client.parse({ messages, schema: silent as never }), /describe itself/)
  await assert.rejects(client.parse({ messages, schema: { type: "object" } } as never), /parse function/)
  assert.throws(() => decode([], [{ name: "lookup", description: "", schema: {} }]), /no parser/)
  assert.equal(sent.body, undefined)
})

test("every protocol describes a schema passed without tool or parse", async () => {
  const at: Record<Protocol, (body: any) => unknown[]> = {
    chat: (b) => [b.tools[0].function.parameters, b.response_format.json_schema.schema],
    responses: (b) => [b.tools[0].parameters, b.text.format.schema],
    anthropic: (b) => [b.tools[0].input_schema, b.output_config.format.schema],
  }
  const schema = z.object({ id: z.string() })
  const open = { type: "object", properties: { id: { type: "string" } }, required: ["id"] }
  for (const protocol of ["chat", "responses", "anthropic"] as const) {
    let body: unknown
    const client = connect("openai/m", {
      key: "k",
      protocol,
      fetch: async (_, init) => {
        body = JSON.parse(String(init.body))
        return new Response("", { status: 400 })
      },
    })
    const tools = [{ name: "lookup", description: "", schema }]
    await assert.rejects(client.generate({ messages, tools, schema, strict: true }), { status: 400 })
    assert.deepEqual(at[protocol](body), [open, { ...open, additionalProperties: false }])
  }
})

test("instructions left undefined never reach the model as text", async () => {
  let body = ""
  const client = connect("anthropic/m", {
    key: "k",
    fetch: async (_, init) => {
      body = String(init.body)
      return new Response("", { status: 400 })
    },
  })
  const turn = { messages, instructions: undefined, tools: undefined, schema: { type: "object" } }
  await assert.rejects(client.generate(turn), { status: 400 })
  assert.match(body, /The required schema/)
  assert.doesNotMatch(body, /undefined/)
})

test("parse drops tools left on a shared turn", async () => {
  const { client, sent } = scripted('{"port":1}')
  const shared = { messages, tools: [{ name: "lookup", description: "", schema: {} }], choice: "required" as const }
  for (const mode of ["native", "prompt"] as const) {
    const { value } = await client.parse({
      ...shared,
      mode,
      schema: { type: "object" },
      parse: async (answer) => (answer as { port: number }).port,
    })
    const port: number = value
    assert.equal(port, 1)
    assert.equal(sent.body.tools, undefined)
    assert.equal(sent.body.tool_choice, undefined)
  }
})

test("Claude gets the limits inside an intersection as descriptions, without closing its parts", async () => {
  let body: any
  const client = connect("anthropic/m", {
    key: "k",
    fetch: async (_, init) => {
      body = JSON.parse(String(init.body))
      return new Response("", { status: 400 })
    },
  })
  const sent = async (schema: Schema) => {
    await assert.rejects(client.parse({ messages, schema }), { status: 400 })
    return body.output_config.format.schema
  }
  const { n } = (await sent(z.object({ n: z.intersection(z.number().min(1), z.number().max(5)) }))).properties
  assert.deepEqual(n.allOf, [
    { type: "number", description: "{minimum: 1}" },
    { type: "number", description: "{maximum: 5}" },
  ])
  // Zod merges objects itself. Other libraries send each one.
  const allOf = ["a", "b"].map((name) => ({ type: "object", properties: { [name]: { type: "string" } } }))
  const schema = {
    "~standard": { validate: (value: unknown) => ({ value }), jsonSchema: { input: () => ({ allOf }) } },
  }
  assert.deepEqual((await sent(schema)).allOf, allOf)
})

test("objects inside an intersection stay open, so another part can add fields", async () => {
  const { client, sent } = scripted('{"x":"X","a":"A"}')
  const part = (name: string) => ({ type: "object", properties: { [name]: { type: "string" } }, required: [name] })
  const nested = (name: string) => ({ type: "object", properties: { profile: part(name) } })
  const allOf = [{ anyOf: [part("x"), part("y")] }, part("a"), nested("name"), nested("role")]
  const schema = {
    "~standard": { validate: (value: unknown) => ({ value }), jsonSchema: { input: () => ({ allOf }) } },
  }
  await client.parse({ messages, schema })
  assert.deepEqual(sent.body.response_format.json_schema.schema.allOf, allOf)
})
