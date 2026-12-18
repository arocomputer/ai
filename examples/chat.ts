// Keep six exchanges in memory. Commit a reply to history only after completion.
import type { Message } from "@arocomputer/ai"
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
      const question: Message = { role: "user", text }
      for await (const event of ai.stream({
        messages: [...history, question],
        signal: stop.signal,
        maxOutput: 256,
        instructions: "Answer concisely. Ask for clarification if you lack context.",
      })) {
        if (event.type === "text") {
          process.stdout.write(event.text)
          continue
        }
        const turn = event.response
        console.log()
        if (turn.outcome !== "text") {
          console.error("Reply omitted from history:", turn.outcome)
          continue
        }
        history.push(question, turn.message)
        if (history.length > 12) history.splice(0, 2)
        if (turn.usageKnown) console.error(turn.usage.input, "in /", turn.usage.output, "out")
      }
    }
    if (process.stdin.isTTY) terminal.prompt()
  }
} catch (error) {
  if (!stop.signal.aborted) throw error
  process.exitCode = 130
} finally {
  terminal.close()
}
