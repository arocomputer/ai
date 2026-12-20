import { createInterface } from "node:readline/promises"
import { Writable } from "node:stream"
import { connect, user } from "@arocomputer/ai"
import { begin } from "@arocomputer/ai/openrouter"

const model = process.env.MODEL
if (!model) throw new Error("Set MODEL to an OpenRouter model ID")
if (!process.stdin.isTTY) throw new Error("Run in an interactive terminal")
const prompt = process.argv[2] ?? "What is a preview server?"
const attempt = begin({ label: "Ai preview example" })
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
  for await (const event of ai.stream({ messages: [user(prompt)], max: 256 })) {
    if (event.type === "text") process.stdout.write(event.text)
    else {
      console.log()
      if (event.reply.outcome !== "text") throw new Error(event.reply.outcome)
      if (event.reply.usage) console.error(event.reply.usage)
    }
  }
} finally {
  terminal.close()
}
