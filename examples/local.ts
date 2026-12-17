// Send one prompt to a local Chat Completions server.
import { connect } from "@arocomputer/ai"

const model = process.env.MODEL
if (!model) throw new Error("Set MODEL to an installed model ID")
const client = connect({ provider: "custom", baseURL: "http://127.0.0.1:11434/v1", model, apiKey: "" })
const result = await client.complete({
  messages: [{ role: "user", text: "Explain a Git merge base in one sentence." }],
  signal: AbortSignal.timeout(60_000),
})
if (result.incomplete) throw new Error(result.incomplete)
console.log(result.message.text)
