import assert from "node:assert/strict"
import { test } from "node:test"
import { connect, type Endpoint } from "../src/index.ts"
import { stream } from "./stream.ts"

function client(fetch: Endpoint["fetch"]) {
  return connect({ provider: "llama.cpp", model: "fixture", apiKey: "", fetch })
}

function answer(content: string, finish = "stop") {
  return stream({ choices: [{ delta: { content }, finish_reason: finish }] })
}

function call(revision: number, name = "read_port") {
  const item = { index: 0, id: "a", function: { name, arguments: JSON.stringify({ revision }) } }
  return stream({ choices: [{ delta: { tool_calls: [item] }, finish_reason: "tool_calls" }] })
}

test("probing requires explicit work and validates context size before contacting the server", async () => {
  let requests = 0
  const ai = client(async () => {
    requests++
    return answer("unrequested")
  })
  await assert.rejects(ai.probe({ tools: false }), TypeError)
  await assert.rejects(ai.probe({ tools: true, context: 16385 }), RangeError)
  assert.equal(requests, 0)
})

test("the probes check actual content, truncation and duplicate fields independently", async () => {
  const ai = client(async (_, init) => {
    const { messages, response_format } = JSON.parse(String(init.body))
    const text = messages.at(-1).content
    const number = text.match(/\d+/)[0]
    if (response_format) return answer(`{"revision":1,"revision":${number}}`)
    if (messages.length === 2) return answer(String(+number + 1))
    return answer(number, text.includes("padding") ? "length" : "stop")
  })
  const result = await ai.probe({ streaming: true, instructions: true, structured: true, context: 20 })
  assert.equal(result.streaming?.status, "pass")
  assert.equal(result.streaming?.outputTokens, undefined)
  assert.equal(result.instructions?.reason, "text")
  assert.equal(result.structured?.reason, "json")
  assert.equal(result.context?.reason, "incomplete")
  assert.equal(result.tools, undefined)
})

test("tool checks reject a valid call to the distractor and a stale revision on retry", async () => {
  let step = 0
  const ai = client(async (_, init) => {
    const { messages } = JSON.parse(String(init.body))
    const revision = Number(messages[0].content.match(/\d+/)[0])
    return call(revision, step++ ? "read_port" : "read_size")
  })
  const result = await ai.probe({ tools: true, recovery: true })
  assert.equal(result.tools?.reason, "call")
  assert.equal(result.recovery?.turns, 2)
  assert.equal(result.recovery?.reason, "call")
})

test("a successful replay uses the actual synthetic tool output and corrects rejected arguments", async () => {
  const ai = client(async (_, init) => {
    const { messages } = JSON.parse(String(init.body))
    const last = messages.at(-1)
    if (last.role === "user") return call(+last.content.match(/\d+/)[0])
    if (last.role !== "tool" || last.tool_call_id !== "a" || messages[1].tool_calls[0].id !== "a")
      return answer("missing replay")
    if (last.content.startsWith("Error")) return call(+last.content.match(/\d+/)[0])
    return answer(String(JSON.parse(last.content).port))
  })
  const result = await ai.probe({ multiTurn: true, recovery: true })
  assert.equal(result.multiTurn?.status, "pass")
  assert.equal(result.recovery?.status, "pass")
  assert.equal(result.multiTurn?.turns, 2)
  assert.equal(result.recovery?.turns, 2)
})

test("request errors stay distinct from capability failures and do not include private text", async () => {
  const ai = client(async () => new Response("private response", { status: 503 }))
  const result = await ai.probe({ tools: true })
  assert.equal(result.tools?.status, "error")
  assert.equal(result.tools?.httpStatus, 503)
  assert.doesNotMatch(JSON.stringify(result), /private response/)
})

test("caller cancellation stops the whole run before the next check", async () => {
  const controller = new AbortController()
  let attempts = 0
  const ai = client(async () => {
    attempts++
    controller.abort()
    return answer("ignored")
  })
  await assert.rejects(ai.probe({ streaming: true, tools: true, signal: controller.signal }), {
    name: "AbortError",
  })
  assert.equal(attempts, 1)
})

test("a completed Responses item without text events cannot pass streaming", async () => {
  const ai = connect({
    provider: "llama.cpp",
    protocol: "responses",
    model: "fixture",
    apiKey: "",
    fetch: async (_, init) => {
      const prompt = JSON.parse(String(init.body)).input[0].content[0].text
      const item = { type: "message", content: [{ type: "output_text", text: prompt.match(/\d+/)[0] }] }
      return stream({ type: "response.completed", response: { output: [item] } })
    },
  })
  const result = await ai.probe({ streaming: true })
  assert.equal(result.streaming?.reason, "stream")
  assert.equal(result.streaming?.firstTextMs, undefined)
})
