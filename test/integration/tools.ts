// Replay growing batches of compiler output through the packed Responses client.
import { type Message } from "@arocomputer/ai"
import { responses } from "@arocomputer/ai/protocols"
import assert from "node:assert/strict"
import { listen } from "./server.ts"

const batches = 24
const width = 4
const messages: Message[] = [{ role: "user", text: "Check the build" }]
const tools = [{ name: "compile", description: "Check one package", schema: { type: "object" } }]
const input = { model: "fixture", instructions: "", messages, tools }
const results: { type: string; call_id: string; output: string }[] = []
let received = 0
let outputs: unknown[] = []
const server = await listen(async (req, res) => {
  const chunks: Buffer[] = []
  for await (const chunk of req) chunks.push(chunk)
  const body = Buffer.concat(chunks)
  received = body.length
  const replay = JSON.parse(body.toString()).input
  outputs = replay.filter((item: { type: string }) => item.type === "function_call_output")
  res.setHeader("content-type", "text/event-stream")
  for (let i = 0; i < width && outputs.length < width * batches; i++) {
    const id = String(outputs.length + i)
    const item = { type: "function_call", call_id: id, name: "compile", arguments: JSON.stringify({ id }) }
    res.write("data: " + JSON.stringify({ type: "response.output_item.done", item }) + "\n\n")
  }
  res.end('data: {"type":"response.completed","response":{"status":"completed"}}\n\n')
})

try {
  const endpoint = { baseURL: server.url, key: "", timeout: { firstByte: 5000 } }
  const client = responses(endpoint)
  for (let turn = 0; turn <= batches; turn++) {
    let reported = 0
    const { message } = await client.generate({
      ...input,
      onStats: (stats) => {
        reported = stats.sent
      },
    })
    assert.equal(reported, received)
    assert.deepEqual(outputs, results)
    assert.equal(message.calls.length, turn === batches ? 0 : width)
    if (turn === batches) break
    messages.push(message)
    for (const { id, name } of message.calls) {
      assert.equal(id, String(results.length))
      const output = id + ": " + "src/路径.ts:4: warning ⚠\n".repeat(512)
      messages.push({ role: "tool", id, name, output })
      results.push({ type: "function_call_output", call_id: id, output })
    }
  }
  const limit = received
  await responses({ ...endpoint, limits: { request: limit } }).generate(input)
  const smaller = responses({ ...endpoint, limits: { request: limit - 1 } })
  await assert.rejects(smaller.generate(input), { code: "request_limit" })
  console.log(results.length + " tool results replayed at the exact " + limit + "-byte request limit")
} finally {
  await server.close()
}
