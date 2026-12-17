// Exercise the public protocol clients with synthetic, fragmented events.
import assert from "node:assert/strict"
import { test } from "node:test"
import { connect, type Endpoint } from "../src/index.ts"
import { stream } from "./stream.ts"

const input = { messages: [{ role: "user" as const, text: "hello" }] }
const item = { type: "function_call", name: "demo.read", call_id: "one", arguments: '{"path":"x"}' }

test("Responses replays native calls and their matching tool results without storing state remotely", async () => {
  const history: any[] = []
  const fetch: Endpoint["fetch"] = async (_, init) => {
    history.push(JSON.parse(String(init.body)))
    return stream({ type: "response.output_item.done", item }, { type: "response.completed", response: { usage: { input_tokens: 8 } } })
  }
  const client = connect({ provider: "chatgpt", apiKey: "test", namespace: "demo", model: "m", fetch })
  const tools = [{ name: "read", description: "Read", parameters: { type: "object" } }]
  const r = await client.complete({ ...input, tools, maxOutput: 128 })
  assert.equal(r.message.calls[0].name, "read")
  assert.equal(r.usage.input, 8)
  await client.complete({ tools, messages: [...input.messages, r.message, { role: "tool", id: "one", name: "read", output: "ok" }] })
  assert.equal(history[0].store, false)
  assert.equal(history[0].max_output_tokens, undefined)
  assert.equal(history[0].tools[0].name, "demo")
  assert.deepEqual(history[1].input.slice(1), [item, { type: "function_call_output", call_id: "one", output: "ok" }])
})

test("invalid output budgets fail before requesting credentials", async () => {
  const client = connect({
    provider: "openai",
    model: "fixture",
    apiKey: async () => assert.fail("requested credentials"),
    fetch: async () => assert.fail("sent a request"),
  })
  for (const maxOutput of [0, -1, 0.5, Number.NaN])
    await assert.rejects(client.complete({ ...input, maxOutput }), /maxOutput/)
})

test("Chat Completions joins tool fragments and streams UTF-8 text", async () => {
  const client = connect({ provider: "custom", baseURL: "https://example.invalid", model: "m", apiKey: "", fetch: async () => stream(
    { choices: [{ delta: { content: "🌍", tool_calls: [{ index: 0, id: "a", function: { name: "write", arguments: "{" } }] } }] },
    { choices: [{ delta: { tool_calls: [{ index: 0, function: { arguments: "}" } }] }, finish_reason: "tool_calls" }] },
  ) })
  const deltas: string[] = []
  const r = await client.complete({ ...input, onText: (s) => deltas.push(s) })
  assert.deepEqual(deltas, ["🌍"])
  assert.deepEqual(r.message.calls, [{ id: "a", name: "write", arguments: "{}" }])
})

test("Messages preserves ambiguous tool input for the application's strict decoder", async () => {
  const args = '{"side":1,"side":2}'
  const client = connect({ provider: "anthropic", model: "m", apiKey: "", fetch: async () => stream(
    { type: "content_block_start", index: 0, content_block: { type: "tool_use", name: "read", id: "a" } },
    { type: "content_block_delta", index: 0, delta: { type: "input_json_delta", partial_json: args } },
    { type: "content_block_stop", index: 0 },
    { type: "message_delta", delta: { stop_reason: "tool_use" } },
    { type: "message_stop" },
  ) })
  assert.equal((await client.complete(input)).message.calls[0].arguments, args)
})

test("a refused rotating key is renewed only once", async () => {
  const renew: boolean[] = []
  const client = connect({ provider: "openai", model: "m", apiKey: async (r) => { renew.push(r); return "test" },
    fetch: async () => new Response("", { status: 401 }) })
  await assert.rejects(client.complete(input), /401/)
  assert.deepEqual(renew, [false, true])
})

test("a plan credential cannot be directed at an API gateway", () => {
  assert.throws(() => connect({ provider: "chatgpt", namespace: "demo", model: "m", apiKey: "test", baseURL: "https://example.invalid" }), /public Responses/)
})
