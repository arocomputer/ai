import { createInterface } from "node:readline/promises"
import { Writable } from "node:stream"
import { beginOpenRouter, connect } from "@arocomputer/ai"

const model = process.env.MODEL
if (!model) throw new Error("Set MODEL to an OpenRouter model ID")
const attempt = beginOpenRouter({ label: "Ai preview example" })
console.log("Open this link in your browser and authorize the example.\n" + attempt.url)
const silent = new Writable({
  write(_chunk, _encoding, done) {
    done()
  },
})
const terminal = createInterface({ input: process.stdin, output: silent, terminal: process.stdin.isTTY })
try {
  process.stdout.write("Single-use authorization code (hidden): ")
  const code = await terminal.question("")
  console.log()
  const apiKey = await attempt.finish(code)
  const ai = connect({ provider: "openrouter", model, apiKey, timeout: 30_000 })
  const turn = await ai.complete({ messages: [{ role: "user", text: "What is a preview server?" }] })
  if (turn.outcome !== "text") throw new Error(turn.outcome)
  console.log(turn.message.text)
} finally {
  terminal.close()
}
