// Use an installed text model on a loopback Chat Completions server.
import { connect } from "@arocomputer/ai"

const { MODEL, AI_PORT = "11434" } = process.env
if (!MODEL) throw new Error("Set MODEL to an installed model ID")
if (!/^\d+$/.test(AI_PORT) || +AI_PORT < 1 || +AI_PORT > 65535) throw new Error("Invalid AI_PORT")

export const ai = connect({
  provider: "custom",
  baseURL: "http://127.0.0.1:" + AI_PORT + "/v1",
  model: MODEL,
  apiKey: "",
  timeout: 60_000,
})
