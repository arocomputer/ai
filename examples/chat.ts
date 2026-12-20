// Keep six exchanges in memory. Commit a reply to history only after completion.
import { user, type Message } from "@arocomputer/ai"
import { createInterface } from "node:readline"
import { ai } from "./local.ts"

const terminal = createInterface({ input: process.stdin, crlfDelay: Infinity })
const history: Message[] = []
const stop = new AbortController()
terminal.on("SIGINT", () => {
  stop.abort()
  terminal.close()
})
if (process.stdin.isTTY) terminal.prompt()
try {
  for await (const line of terminal) {
    const text = line.trim()
    if (text === "/quit") break
    if (text === "/clear") history.length = 0
    else if (text) {
      const question = user(text)
      const stream = ai.stream({
        messages: [...history, question],
        signal: stop.signal,
        maxTokens: 256,
        instructions: "Answer concisely. Ask for clarification if you lack context.",
      })
      for await (const delta of stream) process.stdout.write(delta)
      console.log()
      const { message, outcome, usage } = await stream.reply
      if (outcome === "text") {
        history.push(question, message)
        if (history.length > 12) history.splice(0, 2)
        if (usage) console.error(usage.input, "in /", usage.output, "out")
      } else console.error("Reply omitted from history:", outcome)
    }
    if (process.stdin.isTTY) terminal.prompt()
  }
} catch (error) {
  if (!stop.signal.aborted) throw error
  process.exitCode = 130
} finally {
  terminal.close()
}
