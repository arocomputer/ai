// Decode one short tool turn per protocol, with no network. The Go and Rust
// benchmarks beside this one decode the same bytes, so the numbers compare.
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"

const { connect } = await import("../../ts/dist/index.js")
type Case = { protocol: "responses" | "chat" | "anthropic"; events: object[] }
const cases: Case[] = JSON.parse(readFileSync(new URL("../../fixtures/turns.json", import.meta.url), "utf8"))
const turn = {
  messages: [{ role: "user" as const, text: "Say hello, then look up item 7." }],
  maxTokens: 128,
  tools: [
    {
      name: "lookup",
      description: "Look up one item",
      schema: { type: "object", properties: { id: { type: "integer" } }, required: ["id"] },
    },
  ],
}

for (const { protocol, events } of cases) {
  const body = events.map((event) => `data: ${JSON.stringify(event)}\n\n`).join("")
  const client = connect("custom/fixture", {
    baseURL: "https://example.invalid/v1",
    key: "fixture",
    protocol,
    fetch: async () => new Response(body, { headers: { "content-type": "text/event-stream" } }),
  })
  const reply = await client.generate(turn)
  assert.equal(reply.calls.length, 1)
  for (let i = 0; i < 2_000; i++) await client.generate(turn)
  const turns = 20_000
  const start = performance.now()
  for (let i = 0; i < turns; i++) await client.generate(turn)
  const micros = ((performance.now() - start) * 1000) / turns
  console.log(`${protocol.padEnd(10)} ${micros.toFixed(1)} µs/turn`)
}