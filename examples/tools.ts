// Replay a complete tool round trip against a scripted Chat Completions endpoint.
import { connect, type Message } from "@arocomputer/ai"
import { events } from "./fixture.ts"

const messages: Message[] = [{ role: "user", text: "Which port is the preview on?" }]
const tools = [
  {
    name: "preview_port",
    description: "Return the preview port",
    parameters: { type: "object", properties: {}, additionalProperties: false },
  },
]

const client = connect({
  provider: "custom",
  baseURL: "https://example.invalid/v1",
  model: "demo",
  apiKey: "",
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

const first = await client.complete({ messages, tools })
if (first.incomplete || first.message.calls.length !== 1) throw new Error("Expected one complete call")
const [call] = first.message.calls
if (call.name !== "preview_port" || JSON.stringify(JSON.parse(call.arguments)) !== "{}")
  throw new Error("Unexpected tool or arguments")

messages.push(first.message, { role: "tool", id: call.id, name: call.name, output: "4173" })
const second = await client.complete({ messages, tools })
if (second.incomplete || second.message.calls.length) throw new Error("Expected a final answer")
console.log(second.message.text)
