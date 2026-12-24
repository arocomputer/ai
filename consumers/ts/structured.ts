// Validate an offline Chat Completions answer before using it as a port number.
import { connect } from "@arocomputer/ai"
import { script } from "@arocomputer/ai/test"

const ai = connect("custom/fixture", {
  baseURL: "https://example.invalid/v1",
  key: "",
  fetch: script('{"port":4173}'),
})

const { value } = await ai.parse({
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
