// A one-shot text bridge. Only a completed, tool-free answer reaches stdout.
import { readFileSync } from "node:fs"
import { connect } from "@arocomputer/ai"
import { events } from "../fixture.ts"

const prompt = readFileSync(0, "utf8").trim()
if (!prompt) throw new Error("Expected a prompt on stdin")
const live = process.argv[2] === "--live"
const model = live ? process.env.MODEL : "demo"
const apiKey = live ? process.env.OPENAI_API_KEY : ""
if (!model || apiKey === undefined || (live && !apiKey)) throw new Error("Set MODEL and OPENAI_API_KEY")

const client = connect({
  provider: "openai",
  model,
  apiKey,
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
  const reply = await client.complete({
    messages: [{ role: "user", text: prompt }],
    maxOutput: 256,
    signal: AbortSignal.timeout(30_000),
  })
  if (reply.incomplete || reply.message.calls.length || !reply.message.text) throw new Error()
  console.log(reply.message.text)
} catch {
  console.error("No complete text answer")
  process.exitCode = 1
}
