// Run explicitly with OPENAI_API_KEY and MODEL set. This makes a billable request.
import { connect } from "@arocomputer/ai"

const { OPENAI_API_KEY, MODEL } = process.env
if (!OPENAI_API_KEY || !MODEL) throw new Error("Set OPENAI_API_KEY and MODEL")
const client = connect({ provider: "openai", model: MODEL, apiKey: OPENAI_API_KEY })
const result = await client.complete({
  messages: [{ role: "user", text: "What is a merge base?" }],
  signal: AbortSignal.timeout(30_000),
  onText: (text) => process.stdout.write(text),
})
if (result.incomplete) throw new Error(result.incomplete)
console.log()
console.error(result.usage)
