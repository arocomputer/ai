import { ProviderError, type Key } from "../turn.ts"
import { waitFor } from "../transport/deadline.ts"
import { isObject, readJSON, type FetchOptions } from "../transport/json.ts"

export type GoMeter = { status: "ok" | "rate-limited"; percent: number; resetsAt: string }

/** Reject missing or malformed credentials before sending the user's prompt. */
export function goKey(key: Key): Key {
  function validate(value: string) {
    if (typeof value !== "string" || !value.trim()) throw new Error("Missing OpenCode Go key")
    if (/[^!-~]/.test(value)) throw new Error("Invalid OpenCode Go key")
    return value
  }
  return typeof key === "function" ? async (renew) => validate(await key(renew)) : validate(key)
}

/** Read the subscriber's three usage windows, renewing a supplied key once on HTTP 401. */
export async function openCodeGoUsage(supplied: Key, options: FetchOptions = {}) {
  const signal = options.signal ?? AbortSignal.timeout(30_000)
  const key = goKey(supplied)
  async function read(renew: boolean): Promise<unknown> {
    signal.throwIfAborted()
    const token = typeof key === "string" ? key : await waitFor(key(renew), signal)
    try {
      return await readJSON(
        "https://opencode.ai/inference/go/v1/usage",
        { ...options, signal },
        { headers: { authorization: "Bearer " + token } },
      )
    } catch (error) {
      if (!renew && typeof key === "function" && error instanceof ProviderError && error.status === 401)
        return read(true)
      throw error
    }
  }
  const data = await read(false)
  const usage = isObject(data) && isObject(data.usage) ? data.usage : {}
  function meter(name: string): GoMeter {
    const m = usage[name]
    if (
      !isObject(m) ||
      (m.status !== "ok" && m.status !== "rate-limited") ||
      typeof m.percent !== "number" ||
      !Number.isInteger(m.percent) ||
      m.percent < 0 ||
      m.percent > 100 ||
      typeof m.resetsAt !== "string" ||
      !Number.isFinite(Date.parse(m.resetsAt))
    )
      throw new Error("Invalid OpenCode Go usage")
    return { status: m.status, percent: m.percent, resetsAt: m.resetsAt }
  }
  return { rolling: meter("rolling"), weekly: meter("weekly"), monthly: meter("monthly") }
}
