import { answer, ProviderError, type Message, type Reply, type Request, type Turn } from "../turn.ts"
import { isObject } from "../transport/json.ts"
import { parseUnique } from "../transport/json.ts"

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
  elapsed: number
  /** Milliseconds until the first text. */
  firstText?: number
  /** Tokens across the check. Absent unless every turn reported them. */
  input?: number
  output?: number
}

type Generate = (turn: Turn & Pick<Request, "onText">) => Promise<Reply>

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
async function tools(check: ProbeCheck, turn: Generate, revision: number): Promise<ProbeResult["reason"]> {
  const actions = ["read_size", "read_port"].map((name) => ({
    name,
    description: name === "read_size" ? "Get the build size in bytes." : "Get the preview port number.",
    schema: field("revision"),
  }))
  const messages: Message[] = [
    {
      role: "user",
      text: `Look up the preview port for revision ${revision}. Use the matching tool exactly once. If a revision is stale, retry with the replacement. After success reply only with the port number.`,
    },
  ]
  const reply = await turn({ messages, tools: actions, choice: "required" })
  const [call] = reply.calls
  if (reply.outcome !== "text" && reply.outcome !== "tools") return "incomplete"
  if (
    reply.outcome !== "tools" ||
    reply.calls.length !== 1 ||
    call.name !== "read_port" ||
    !matches(call.arguments, "revision", revision)
  )
    return "call"
  if (check === "tools") return

  const retry = check === "recovery"
  const expected = retry ? revision + 1 : 1024 + (marker() % 8000)
  const output = retry
    ? `Error: stale revision. Retry with revision ${expected}.`
    : JSON.stringify({ port: expected })
  messages.push(reply.message, answer(call, output))
  const next = await turn({ messages, tools: actions, choice: retry ? "required" : "none" })
  if (next.outcome !== "text" && next.outcome !== "tools") return "incomplete"
  if (!retry) return next.outcome === "text" && next.text.trim() === String(expected) ? undefined : "text"
  const [corrected] = next.calls
  if (
    next.outcome !== "tools" ||
    next.calls.length !== 1 ||
    corrected.name !== call.name ||
    !matches(corrected.arguments, "revision", expected)
  )
    return "call"
}

async function exercise(check: ProbeCheck, turn: Generate, padding?: number): Promise<ProbeResult["reason"]> {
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
    strict: !!schema,
    onText: (s) => {
      deltas += s
    },
  })
  if (reply.outcome !== "text") return "incomplete"
  if (check === "streaming" && (!deltas || deltas !== reply.text)) return "stream"
  if (schema) return matches(reply.text, "revision", value) ? undefined : "json"
  return reply.text.trim() === String(value) ? undefined : "text"
}

/** Record observations for this invocation only. `maxTokens` limits each reply. Never expose response bodies or provider errors. */
export async function probe(generate: Generate, options: ProbeOptions, maxTokens: number | undefined) {
  const { context, session, signal } = options
  if (context !== undefined && (!Number.isSafeInteger(context) || context < 1 || context > 16384))
    throw new RangeError("context must be 1 to 16384 filler words")
  const selected = checks.filter((key) => (key === "context" ? context !== undefined : options[key] === true))
  if (!selected.length) throw new TypeError("Select at least one probe")
  const results: Partial<Record<ProbeCheck, ProbeResult>> = {}
  for (const check of selected) {
    signal?.throwIfAborted()
    const start = performance.now()
    const result: ProbeResult = { status: "pass", turns: 0, elapsed: 0 }
    let input = 0,
      output = 0,
      known = true
    try {
      const reason = await exercise(
        check,
        async (turn) => {
          signal?.throwIfAborted()
          result.turns++
          const reply = await generate({
            ...turn,
            signal,
            session,
            maxTokens,
            onText(chunk) {
              result.firstText ??= performance.now() - start
              turn.onText?.(chunk)
            },
          })
          if (!reply.usage) known = false
          input += reply.usage?.input ?? 0
          output += reply.usage?.output ?? 0
          return reply
        },
        context,
      )
      if (reason) {
        result.status = "fail"
        result.reason = reason
      }
      if (known) {
        result.input = input
        result.output = output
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
    result.elapsed = performance.now() - start
    results[check] = result
  }
  return results
}
