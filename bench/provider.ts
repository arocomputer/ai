// One explicit provider request. Compare Ai's accounting with the original usage frames.
import { connect, ProviderError, type Connection, type Protocol } from "@arocomputer/ai"
import assert from "node:assert/strict"

const [target, flag] = process.argv.slice(2)
const model = process.env.MODEL
if (!model) throw new Error("Set MODEL to a model available on the selected provider")

function destination(): Pick<Connection, "provider" | "apiKey" | "baseURL"> & { protocol: Protocol } {
  if (target === "chat" || target === "responses" || target === "messages") {
    const port = process.env.AI_PORT ?? "11434"
    if (!/^\d+$/.test(port) || +port < 1 || +port > 65535) throw new Error("Invalid AI_PORT")
    return {
      provider: "custom",
      protocol: target === "messages" ? "anthropic" : target,
      baseURL: "http://127.0.0.1:" + port + "/v1",
      apiKey: "",
    }
  }
  if (flag !== "--live") throw new Error("Hosted requests require an explicit provider and --live")
  const keys = {
    openai: process.env.OPENAI_API_KEY,
    google: process.env.GEMINI_API_KEY,
    anthropic: process.env.ANTHROPIC_API_KEY,
    "opencode-go": process.env.OPENCODE_API_KEY,
  }
  if (target !== "openai" && target !== "google" && target !== "anthropic" && target !== "opencode-go")
    throw new Error("Unknown provider")
  const apiKey = keys[target]
  if (!apiKey) throw new Error("Missing provider key")
  return {
    provider: target,
    apiKey,
    protocol: target === "openai" ? "responses" : target === "anthropic" ? "anthropic" : "chat",
  }
}

function counts(body: string, protocol: Protocol) {
  const usage: Record<string, number> = {}
  for (const line of body.split(/\r\n|\r|\n/)) {
    if (!line.startsWith("data:")) continue
    const data = line.slice(5).trim()
    if (!data || data === "[DONE]") continue
    const event = JSON.parse(data)
    if (protocol === "anthropic") {
      const u = event.message?.usage ?? event.usage
      if (u) Object.assign(usage, u)
    } else if (protocol === "chat" && event.usage) {
      const u = event.usage
      return {
        input: u.prompt_tokens,
        output: u.completion_tokens,
        cached: u.prompt_tokens_details?.cached_tokens ?? 0,
      }
    } else if (protocol === "responses" && event.type === "response.completed" && event.response.usage) {
      const u = event.response.usage
      return {
        input: u.input_tokens,
        output: u.output_tokens,
        cached: u.input_tokens_details?.cached_tokens ?? 0,
      }
    }
  }
  if (protocol !== "anthropic" || usage.input_tokens == null || usage.output_tokens == null)
    throw new Error("Usage not reported")
  const cached = usage.cache_read_input_tokens ?? 0,
    writes = usage.cache_creation_input_tokens ?? 0
  return {
    input: usage.input_tokens + cached + writes,
    output: usage.output_tokens,
    cached,
    ...(writes ? { cacheWrite: writes } : {}),
  }
}

const settings = destination()
let wire: Promise<string> | undefined
const ai = connect({
  ...settings,
  model,
  userAgent: "arocomputer-ai-check/1.0",
  timeout: 30000,
  async fetch(url, init) {
    const res = await fetch(url, init)
    if (res.ok)
      wire = res
        .clone()
        .text()
        .catch(() => "")
    return res
  },
})
try {
  let text = ""
  const reply = await ai.complete({
    messages: [
      {
        role: "user",
        text: "In one sentence explain why JSON.stringify({port:undefined}) returns an empty object.",
      },
    ],
    session: settings.provider === "opencode-go" ? crypto.randomUUID() : undefined,
    maxOutput: 256,
    onText: (chunk) => (text += chunk),
    signal: AbortSignal.timeout(35000),
  })
  assert.equal(reply.outcome, "text")
  assert.ok(text && text === reply.message.text)
  assert.ok(reply.usageKnown && wire)
  assert.deepEqual(reply.usage, counts(await wire, settings.protocol))
  console.log(target, "stream and usage match", reply.usage)
} catch (error) {
  console.error(
    target,
    "check failed",
    error instanceof ProviderError
      ? [error.status, error.code]
      : error instanceof Error
        ? error.name
        : "unknown",
  )
  process.exitCode = 1
}
