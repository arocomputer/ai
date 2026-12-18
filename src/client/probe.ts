import { ProviderError, type Message, type Response, type Turn } from "../turn.ts"
import { isObject } from "../transport/json.ts"
import { parseUnique } from "./parse.ts"

const checks = [
  "streaming",
  "instructions",
  "structured",
  "tools",
  "multiTurn",
  "recovery",
  "context",
] as const
export type ProbeCheck = (typeof checks)[number]

/** Each selected check sends one synthetic turn, or two for multiTurn and recovery. */
export type ProbeOptions = Partial<Record<Exclude<ProbeCheck, "context">, boolean>> & {
  /** Number of filler words between the marker and the question. */
  context?: number
  signal?: AbortSignal
  session?: string
}

export type ProbeResult = {
  status: "pass" | "fail" | "error"
  reason?: "text" | "stream" | "json" | "call" | "incomplete" | "invalid_turn" | "request"
  httpStatus?: number
  turns: number
  elapsedMs: number
  firstTextMs?: number
  inputTokens?: number
  outputTokens?: number
}

type Complete = (turn: Turn) => Promise<Response>

function marker() {
  return 10000 + (crypto.getRandomValues(new Uint32Array(1))[0] % 90000)
}

function matches(text: string, key: string, expected: number) {
  try {
    const data = parseUnique(text)
    return isObject(data) && Object.keys(data).length === 1 && data[key] === expected
  } catch {
    return false
  }
}

function field(key: string) {
  return {
    type: "object",
    properties: { [key]: { type: "integer" } },
    required: [key],
    additionalProperties: false,
  }
}

/** Probe a tool choice without executing any proposed calls or sending application data. */
async function tools(check: ProbeCheck, turn: Complete, revision: number): Promise<ProbeResult["reason"]> {
  const actions = ["read_size", "read_port"].map((name) => ({
    name,
    description: name === "read_size" ? "Get the build size in bytes." : "Get the preview port number.",
    parameters: field("revision"),
  }))
  const messages: Message[] = [
    {
      role: "user",
      text: `Look up the preview port for revision ${revision}. Use the matching tool exactly once. If a revision is stale, retry with the replacement. After success reply only with the port number.`,
    },
  ]
  const reply = await turn({ messages, tools: actions, toolChoice: "required" })
  const [call] = reply.message.calls
  if (reply.incomplete) return "incomplete"
  if (
    reply.outcome !== "tools" ||
    reply.message.calls.length !== 1 ||
    call.name !== "read_port" ||
    !matches(call.arguments, "revision", revision)
  )
    return "call"
  if (check === "tools") return

  const retry = check === "recovery"
  const answer = retry ? revision + 1 : 1024 + (marker() % 8000)
  const output = retry
    ? `Error: stale revision. Retry with revision ${answer}.`
    : JSON.stringify({ port: answer })
  messages.push(reply.message, { role: "tool", id: call.id, name: call.name, output })
  const next = await turn({ messages, tools: actions, toolChoice: retry ? "required" : "none" })
  if (next.incomplete) return "incomplete"
  if (!retry)
    return next.outcome === "text" && next.message.text.trim() === String(answer) ? undefined : "text"
  const [corrected] = next.message.calls
  if (
    next.outcome !== "tools" ||
    next.message.calls.length !== 1 ||
    corrected.name !== call.name ||
    !matches(corrected.arguments, "revision", answer)
  )
    return "call"
}

async function exercise(check: ProbeCheck, turn: Complete, padding?: number): Promise<ProbeResult["reason"]> {
  const value = marker()
  if (check === "tools" || check === "multiTurn" || check === "recovery") return tools(check, turn, value)
  let text = `Reply with only this number: ${value}`
  let instructions: string | undefined
  let schema: object | undefined
  if (check === "instructions") {
    instructions = "Reply only with the first number from the user, without explanation."
    text = `${value} and ${value + 1}`
  } else if (check === "structured") {
    text = `Return a JSON object containing only the integer revision ${value} under the key "revision".`
    schema = field("revision")
  } else if (check === "context") {
    text = `The reference number is ${value}.\n${"padding ".repeat(padding!)}\nReturn just the reference number from the start.`
  }
  let deltas = ""
  const reply = await turn({
    messages: [{ role: "user", text }],
    instructions,
    schema,
    strictSchema: !!schema,
    onText: (s) => {
      deltas += s
    },
  })
  if (reply.outcome !== "text" || reply.incomplete) return "incomplete"
  if (check === "streaming" && (!deltas || deltas !== reply.message.text)) return "stream"
  if (schema) return matches(reply.message.text, "revision", value) ? undefined : "json"
  return reply.message.text.trim() === String(value) ? undefined : "text"
}

/** Record observations for this invocation only. Never expose response bodies or provider errors. */
export async function probe(complete: Complete, options: ProbeOptions) {
  const { context, session, signal } = options
  if (context !== undefined && (!Number.isSafeInteger(context) || context < 1 || context > 16384))
    throw new RangeError("context must be 1 to 16384 filler words")
  const selected = checks.filter((key) => (key === "context" ? context !== undefined : options[key] === true))
  if (!selected.length) throw new TypeError("Select at least one probe")
  const results: Partial<Record<ProbeCheck, ProbeResult>> = {}
  for (const check of selected) {
    signal?.throwIfAborted()
    const start = performance.now()
    const result: ProbeResult = { status: "pass", turns: 0, elapsedMs: 0 }
    let input = 0,
      output = 0,
      known = true
    try {
      const reason = await exercise(
        check,
        async (turn) => {
          signal?.throwIfAborted()
          result.turns++
          const reply = await complete({
            ...turn,
            signal,
            session,
            maxOutput: 256,
            onText(chunk) {
              result.firstTextMs ??= performance.now() - start
              turn.onText?.(chunk)
            },
          })
          if (!reply.usageKnown) known = false
          input += reply.usage.input
          output += reply.usage.output
          return reply
        },
        context,
      )
      if (reason) {
        result.status = "fail"
        result.reason = reason
      }
      if (known) {
        result.inputTokens = input
        result.outputTokens = output
      }
    } catch (error) {
      if (error instanceof ProviderError && error.code === "invalid_turn") {
        result.status = "fail"
        result.reason = "invalid_turn"
      } else {
        result.status = "error"
        result.reason = "request"
      }
      if (error instanceof ProviderError && error.status) result.httpStatus = error.status
    }
    signal?.throwIfAborted()
    result.elapsedMs = performance.now() - start
    results[check] = result
  }
  return results
}
