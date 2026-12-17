// A billable Anthropic Messages turn with an explicit output budget.
import { connect } from "@arocomputer/ai"

const { ANTHROPIC_API_KEY, MODEL } = process.env
if (!ANTHROPIC_API_KEY || !MODEL) throw new Error("Set ANTHROPIC_API_KEY and MODEL")
const client = connect({ provider: "anthropic", model: MODEL, apiKey: ANTHROPIC_API_KEY })
const result = await client.complete({
  messages: [{ role: "user", text: "Explain how a Git bisect works in two sentences." }],
  maxOutput: 256,
  signal: AbortSignal.timeout(30_000),
})
if (result.incomplete) throw new Error(result.incomplete)
console.log(result.message.text)
console.error(result.usage)
