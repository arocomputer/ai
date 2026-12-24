import { createInterface } from "node:readline/promises"
import { Writable } from "node:stream"
import { connect, user } from "@arocomputer/ai"
import * as openrouter from "@arocomputer/ai/openrouter"

const model = process.env.MODEL
if (!model) throw new Error("Set MODEL to an OpenRouter model ID")
if (!process.stdin.isTTY) throw new Error("Run in an interactive terminal")
const prompt = process.argv[2] ?? "What is a preview server?"
const attempt = openrouter.begin({ label: "Ai preview example" })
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
  const key = await attempt.finish(code)
  const ai = connect(`openrouter/${model}`, { key, timeout: 30_000 })
  const stream = ai.stream({ messages: [user(prompt)], maxTokens: 256 })
  for await (const text of stream) process.stdout.write(text)
  console.log()
  const { outcome, usage } = await stream.reply
  if (outcome !== "text") throw new Error(outcome)
  if (usage) console.error(usage)
} finally {
  terminal.close()
}
