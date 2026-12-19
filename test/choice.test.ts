// Compare provider-specific requests and enforce the caller’s policy on the entire reply.
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { test } from "node:test"
import { connect, type Protocol, type ToolChoice } from "../ts/index.ts"
import { stream } from "./stream.ts"

const tools = ["lookup", "finish"].map((name) => ({
  name,
  description: name,
  parameters: { type: "object" },
}))
const input = { messages: [{ role: "user" as const, text: "Look it up" }], tools }
const fixtures: { protocol: Protocol; events: object[] }[] = JSON.parse(
  readFileSync(new URL("../fixtures/turns.json", import.meta.url), "utf8"),
)

for (const { protocol, events } of fixtures) {
  test(protocol + " translates tool choices and rejects disallowed results", async () => {
    const sent: unknown[] = []
    const ai = connect({
      provider: "custom",
      baseURL: "https://example.invalid",
      model: "fixture",
      apiKey: "",
      protocol,
      fetch: async (_, init) => {
        const body = JSON.parse(String(init.body))
        if (body.tool_choice?.type === "function") assert.equal(body.parallel_tool_calls, false)
        sent.push(body.tool_choice)
        return stream(...events)
      },
    })
    const run = (toolChoice?: ToolChoice) => ai.complete({ ...input, toolChoice })
    await run()
    await run("auto")
    await run("required")
    await run({ name: "lookup" })
    await assert.rejects(run("none"), { code: "invalid_turn" })
    const named = {
      responses: { type: "function", name: "lookup" },
      chat: { type: "function", function: { name: "lookup" } },
      anthropic: { type: "tool", name: "lookup", disable_parallel_tool_use: true },
    }
    assert.deepEqual(
      sent,
      protocol === "anthropic"
        ? [undefined, { type: "auto" }, { type: "any" }, named.anthropic, { type: "none" }]
        : [undefined, "auto", "required", named[protocol], "none"],
    )
    await assert.rejects(run({ name: "finish" }), { code: "invalid_turn" })
    await assert.rejects(ai.complete({ ...input, tools: [tools[1]], toolChoice: "required" }), {
      code: "invalid_turn",
    })
  })
}

test("llama.cpp Responses requires only the selected tool and rejects a different call", async () => {
  let returned = "finish"
  const ai = connect({
    provider: "llama.cpp",
    protocol: "responses",
    baseURL: "https://example.invalid/inference/v1/",
    model: "fixture",
    apiKey: "test",
    fetch: async (url, init) => {
      assert.equal(url, "https://example.invalid/inference/v1/responses")
      assert.equal(new Headers(init.headers).get("authorization"), "Bearer test")
      const body = JSON.parse(String(init.body))
      assert.equal(body.tool_choice, "required")
      assert.equal(body.parallel_tool_calls, false)
      assert.deepEqual(body.tools, [{ type: "function", ...tools[1] }])
      const item = { type: "function_call", name: returned, call_id: "a", arguments: "{}" }
      return stream({ type: "response.completed", response: { output: [item] } })
    },
  })
  const request = { ...input, toolChoice: { name: "finish" } }
  const reply = await ai.complete(request)
  assert.deepEqual(reply.message.calls.map((call) => call.name), ["finish"])
  returned = "lookup"
  await assert.rejects(ai.complete(request), { code: "invalid_turn" })
})

test("a named choice in a namespace requires the sole selected function", async () => {
  const ai = connect({
    provider: "chatgpt",
    namespace: "demo",
    apiKey: "",
    model: "fixture",
    fetch: async (_, init) => {
      const body = JSON.parse(String(init.body))
      assert.equal(body.tool_choice, "required")
      assert.equal(body.tools[0].name, "demo")
      assert.deepEqual(
        body.tools[0].tools.map((t: { name: string }) => t.name),
        ["lookup"],
      )
      const item = { type: "function_call", name: "demo.lookup", call_id: "a", arguments: "{}" }
      return stream({ type: "response.completed", response: { output: [item] } })
    },
  })
  const reply = await ai.complete({ ...input, toolChoice: { name: "lookup" } })
  assert.equal(reply.message.calls[0].name, "lookup")
})

test("invalid choices and incompatible thinking fail before key lookup", async () => {
  const ai = connect({
    provider: "anthropic",
    model: "fixture",
    apiKey: async () => assert.fail("key lookup"),
  })
  await assert.rejects(ai.complete({ messages: [], toolChoice: "required" }), TypeError)
  await assert.rejects(ai.complete({ ...input, toolChoice: { name: "missing" } }), TypeError)
  await assert.rejects(ai.complete({ ...input, toolChoice: "required", effort: "high" }), TypeError)
  await assert.rejects(ai.complete({ ...input, tools: [tools[0], tools[0]], toolChoice: "auto" }), TypeError)
})

test("required fails on prose, preserves refusals and truncation, and never exposes a mixed batch", async () => {
  const call = { type: "function_call", name: "lookup", call_id: "a", arguments: "{}" }
  let output: object[] = [{ type: "message", content: [{ type: "output_text", text: "Ready" }] }]
  let status = "completed"
  const ai = connect({
    provider: "openai",
    model: "fixture",
    apiKey: "",
    fetch: async () => stream({ type: "response." + status, response: { status, output } }),
  })
  const request = { ...input, toolChoice: "required" as const }
  await assert.rejects(ai.complete(request), { code: "invalid_turn" })
  output = [call, { ...call, name: "finish", call_id: "b" }]
  await assert.rejects(ai.complete({ ...input, toolChoice: { name: "lookup" } }), { code: "invalid_turn" })
  assert.equal((await ai.complete(request)).message.calls.length, 2)
  output = [{ type: "message", content: [{ type: "refusal" }] }]
  assert.equal((await ai.complete(request)).outcome, "refused")
  status = "incomplete"
  output = [call]
  const result = await ai.complete(request)
  assert.equal(result.outcome, "truncated")
  assert.deepEqual(result.message.calls, [])
})
