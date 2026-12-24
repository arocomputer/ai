// Retry a temporary failure before any text is visible, within a deadline.
import { chat, retry } from "@arocomputer/ai/protocols"
import { script } from "@arocomputer/ai/test"

const model = script({ status: 503 }, "Ready")
const provider = chat({
  baseURL: "https://example.invalid/v1",
  key: "",
  fetch: model,
})

const client = retry(provider, { budget: 3000, slow: 1000 })
const turn = await client.generate({
  model: "demo",
  instructions: "",
  tools: [],
  signal: AbortSignal.timeout(5000),
  messages: [{ role: "user", text: "Status?" }],
})
if (turn.outcome !== "text") throw new Error(turn.outcome)
console.log(turn.text, model.requests.length)
