// Validate an offline Chat Completions answer before using it as a port number.
import { connect } from "@arocomputer/ai"
import { events } from "./fixture.ts"

const ai = connect({
  provider: "custom",
  baseURL: "https://example.invalid/v1",
  apiKey: "",
  model: "fixture",
  fetch: async () => events({
    choices: [{ delta: { content: '{"port":4173}' }, finish_reason: "stop" }],
  }),
})

const { value } = await ai.structured({
  messages: [{ role: "user", text: "What port is the preview on?" }],
  schema: {
    type: "object",
    properties: { port: { type: "integer" } },
    required: ["port"],
    additionalProperties: false,
  },
  parse(answer) {
    if (!answer || typeof answer !== "object" || !("port" in answer) || Object.keys(answer).length !== 1)
      throw new Error("Expected a port")
    const { port } = answer
    if (typeof port !== "number" || !Number.isInteger(port) || port < 1 || port > 65535)
      throw new Error("Invalid port")
    return port
  },
})

console.log(value)
