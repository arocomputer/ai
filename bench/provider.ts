// Opt-in provider checks compare each turn with its original usage frames.
import {
  connect,
  ProviderError,
  type Connection,
  type Message,
  type Protocol,
  type Response,
} from "@arocomputer/ai"
import assert from "node:assert/strict"

const [target, ...flags] = process.argv.slice(2)
if (flags.some((flag) => !["--llama", "--live", "--suite", "--named"].includes(flag)))
  throw new Error("Unknown flag")
const named = flags.includes("--named")
const model = process.env.MODEL
if (!model) throw new Error("Set MODEL to a model available on the selected provider")

function destination(): Pick<Connection, "provider" | "apiKey" | "baseURL"> & { protocol: Protocol } {
  const llama = flags.includes("--llama")
  if (target === "chat" || target === "responses" || target === "messages") {
    const port = process.env.AI_PORT ?? (llama ? "8080" : "11434")
    if (!/^\d+$/.test(port) || +port < 1 || +port > 65535) throw new Error("Invalid AI_PORT")
    return {
      provider: llama ? "llama.cpp" : "custom",
      protocol: target === "messages" ? "anthropic" : target,
      baseURL: "http://127.0.0.1:" + port + "/v1",
      apiKey: "",
    }
  }
  if (llama) throw new Error("--llama requires chat, responses or messages")
  if (!flags.includes("--live")) throw new Error("Hosted requests require an explicit provider and --live")
  const keys = {
    openai: process.env.OPENAI_API_KEY,
    google: process.env.GEMINI_API_KEY,
    openrouter: process.env.OPENROUTER_API_KEY,
    anthropic: process.env.ANTHROPIC_API_KEY,
    "opencode-go": process.env.OPENCODE_API_KEY,
  }
  if (
    target !== "openai" &&
    target !== "google" &&
    target !== "anthropic" &&
    target !== "opencode-go" &&
    target !== "openrouter"
  )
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
  timeout: 60000,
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
const session = settings.provider === "opencode-go" ? crypto.randomUUID() : undefined
const base = { session, maxOutput: 256 }
let step = "stream"
let started = performance.now()

async function verify(reply: Response) {
  assert.ok(reply.usageKnown && wire)
  assert.deepEqual(reply.usage, counts(await wire, settings.protocol))
  wire = undefined
  console.log(target, step, Math.round(performance.now() - started) + "ms", reply.usage)
}

async function exchange() {
  const messages: Message[] = [
    {
      role: "user",
      text: named
        ? "Call preview to look up the preview port. Wait for the result, then call docs. Reply with both port numbers."
        : "Call both preview and docs to look up their ports. Reply with both numbers.",
    },
  ]
  const ports = new Map([
    ["preview", "4173"],
    ["docs", "5782"],
  ])
  const tools = [...ports.keys()].map((name) => ({
    name,
    description: "Get the " + name + " port",
    parameters: { type: "object", properties: {}, additionalProperties: false },
  }))
  while (ports.size) {
    step = "tools"
    started = performance.now()
    const remaining = tools.filter((t) => ports.has(t.name))
    const turn = await ai.complete({
      ...base,
      messages,
      tools: remaining,
      instructions: named ? "Call only " + remaining[0].name + " exactly once this turn." : undefined,
      toolChoice: named ? { name: remaining[0].name } : "required",
    })
    assert.equal(turn.outcome, "tools")
    if (named) assert.deepEqual(turn.message.calls.map((call) => call.name), [remaining[0].name])
    else assert.ok(turn.message.calls.length > 0)
    await verify(turn)
    messages.push(turn.message)
    for (const { id, name, arguments: args } of turn.message.calls) {
      const output = ports.get(name)
      assert.ok(output)
      assert.deepEqual(JSON.parse(args), {})
      messages.push({ role: "tool", id, name, output })
      ports.delete(name)
    }
  }
  step = "follow-up"
  started = performance.now()
  const answer = await ai.complete({ ...base, tools, messages, toolChoice: "none" })
  assert.equal(answer.outcome, "text")
  assert.match(answer.message.text, /\b4173\b/)
  assert.match(answer.message.text, /\b5782\b/)
  await verify(answer)
}

async function structured() {
  step = "structured"
  started = performance.now()
  const { response } = await ai.structured({
    ...base,
    messages: [{ role: "user", text: 'Return only JSON for port 4173, with one integer field "port".' }],
    schema: {
      type: "object",
      properties: { port: { type: "integer" } },
      required: ["port"],
      additionalProperties: false,
    },
    parse(value) {
      assert.deepEqual(value, { port: 4173 })
      return value
    },
  })
  await verify(response)
}

try {
  let text = ""
  const reply = await ai.complete({
    ...base,
    messages: [
      {
        role: "user",
        text: "In one sentence explain why JSON.stringify({port:undefined}) returns an empty object.",
      },
    ],
    onText: (chunk) => (text += chunk),
  })
  assert.equal(reply.outcome, "text")
  assert.ok(text && text === reply.message.text)
  await verify(reply)
  if (flags.includes("--suite") || named) {
    await exchange()
    await structured()
  }
} catch (error) {
  console.error(
    target,
    step,
    "check failed",
    error instanceof ProviderError
      ? [error.status, error.code]
      : error instanceof Error
        ? error.name
        : "unknown",
  )
  process.exitCode = 1
}
