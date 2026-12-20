// Replay a complete tool round trip against a scripted Chat Completions endpoint.
import { answer, connect, decode, tool, type Message } from "@arocomputer/ai"
import { events } from "./fixture.ts"

const messages: Message[] = [{ role: "user", text: "Which port is the preview on?" }]
const tools = [
  tool({
    name: "preview_port",
    description: "Return the preview port",
    schema: { type: "object", properties: {}, additionalProperties: false },
    parse(value) {
      if (!value || typeof value !== "object" || Object.keys(value).length)
        throw new Error("Expected an empty object")
      return {}
    },
  }),
]

const client = connect("custom/demo", {
  baseURL: "https://example.invalid/v1",
  key: "",
  async fetch(_, init) {
    const last = JSON.parse(String(init.body)).messages.at(-1)
    if (last.role === "user") {
      const call = { index: 0, id: "p1", function: { name: "preview_port", arguments: "{}" } }
      return events({ choices: [{ delta: { tool_calls: [call] }, finish_reason: "tool_calls" }] })
    }
    if (last.role !== "tool" || last.tool_call_id !== "p1") throw new Error("Missing tool result")
    return events({
      choices: [{ delta: { content: "Preview port " + last.content }, finish_reason: "stop" }],
    })
  },
})

const first = await client.generate({ messages, tools })
if (first.outcome !== "tools" || first.calls.length !== 1) throw new Error("Expected one complete call")
const [call] = decode(first.calls, tools)

messages.push(first.message, answer(call, "4173"))
const second = await client.generate({ messages, tools })
if (second.outcome !== "text") throw new Error("Expected a final answer")
console.log(second.text)
