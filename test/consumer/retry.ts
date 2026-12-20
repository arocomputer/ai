// Retry a temporary failure before any text is visible, within a deadline.
import { chat, withRetries } from "@arocomputer/ai"
import { events } from "./fixture.ts"

let attempts = 0
const provider = chat({
  url: "https://example.invalid/v1",
  key: "",
  async fetch() {
    if (++attempts === 1) return new Response("", { status: 503, headers: { "retry-after": "0" } })
    return events({ choices: [{ delta: { content: "Ready" }, finish_reason: "stop" }] })
  },
})

const client = withRetries(provider, undefined, { budget: 3000, slow: 1000 })
const turn = await client.generate({
  model: "demo",
  instructions: "",
  tools: [],
  signal: AbortSignal.timeout(5000),
  messages: [{ role: "user", text: "Status?" }],
})
if (turn.outcome !== "text") throw new Error(turn.outcome)
console.log(turn.text, attempts)
