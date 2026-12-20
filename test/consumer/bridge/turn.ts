// A one-shot text bridge. Only a completed, tool-free answer reaches stdout.
import { readFileSync } from "node:fs"
import { connect } from "@arocomputer/ai"
import { events } from "../fixture.ts"

const prompt = readFileSync(0, "utf8").trim()
if (!prompt) throw new Error("Expected a prompt on stdin")
const live = process.argv[2] === "--live"
const model = live ? process.env.MODEL : "demo"
const key = live ? process.env.OPENAI_API_KEY : "offline"
if (!model || !key) throw new Error("Set MODEL and OPENAI_API_KEY")

const client = connect(`openai/${model}`, {
  key,
  fetch: live
    ? undefined
    : async (_, init) => {
        const text = "Offline echo " + JSON.parse(String(init.body)).input[0].content[0].text
        const item = { type: "message", content: [{ type: "output_text", text }] }
        return events(
          { type: "response.output_item.done", item },
          { type: "response.completed", response: { status: "completed" } },
        )
      },
})
try {
  const reply = await client.generate({
    messages: [{ role: "user", text: prompt }],
    maxTokens: 256,
    signal: AbortSignal.timeout(30_000),
  })
  if (reply.outcome !== "text" || !reply.text) throw new Error()
  console.log(reply.text)
} catch {
  console.error("No complete text answer")
  process.exitCode = 1
}
