// Normalize provider outcomes before a caller can see any proposed calls.
import { ProviderError, type Call, type Native, type Reply } from "../turn.ts"

export function invalid(message: string): never {
  throw new ProviderError(message, { status: 200, code: "invalid_turn" })
}

/** Validate the whole batch without rewriting the provider's argument strings. */
function validateCalls(calls: Call[]) {
  const ids = new Set<string>()
  for (const call of calls) {
    for (const value of [call.id, call.name])
      if (typeof value !== "string" || !value.trim() || /[\x00-\x1f\x7f]/.test(value))
        invalid("missing or invalid tool identity")
    if (ids.has(call.id)) invalid("duplicate tool call ID")
    ids.add(call.id)
    if (typeof call.arguments !== "string") invalid("missing tool arguments")
    let args: unknown
    try {
      args = JSON.parse(call.arguments)
    } catch {
      invalid("invalid JSON tool arguments")
    }
    if (!args || typeof args !== "object" || Array.isArray(args)) invalid("expected object tool arguments")
  }
}

type Result = {
  text: string
  calls: Call[]
  native?: Native
  model?: string
  stop: string
  incomplete?: string
  input?: number
  output?: number
  cached?: number
  cacheWrite?: number
}

/** Keep incomplete results out of executable call batches and native call replay. */
export function result(r: Result): Reply {
  const { text, model, stop, incomplete } = r
  if (typeof stop !== "string" || !stop || (model != null && typeof model !== "string"))
    invalid("invalid provider metadata")
  if (incomplete !== undefined && (typeof incomplete !== "string" || !incomplete))
    invalid("invalid stop reason")
  const calls = incomplete ? [] : r.calls
  validateCalls(calls)
  const refused = incomplete === "refusal" || incomplete === "content_filter"
  const outcome = refused
    ? "refused"
    : incomplete === "pause_turn"
      ? "paused"
      : incomplete
        ? "truncated"
        : calls.length
          ? "tools"
          : "text"
  for (const n of [r.input, r.output, r.cached, r.cacheWrite])
    if (n != null && (!Number.isSafeInteger(n) || n < 0)) invalid("invalid token usage")
  const cached = r.cached ?? 0
  const writes = r.cacheWrite ?? 0
  const input = (r.input ?? 0) + (r.native?.protocol === "anthropic" ? cached + writes : 0)
  if (!Number.isSafeInteger(input) || (r.input != null && cached > input)) invalid("inconsistent token usage")
  const message: Reply["message"] = { role: "assistant", text, calls }
  if (r.native && (!incomplete || (outcome === "paused" && !r.calls.length))) message.native = r.native
  return {
    text,
    calls,
    message,
    outcome,
    stop,
    model,
    ...(r.input == null || r.output == null
      ? {}
      : { usage: { input, output: r.output, cached, ...(writes ? { cacheWrite: writes } : {}) } }),
  }
}
