import { isObject, readJSON, type FetchOptions } from "../transport/json.ts"

export type GoMeter = { status: "ok" | "rate-limited"; percent: number; resetsAt: string }

/** Read the subscriber's three OpenCode Go usage windows without making a model request. */
export async function openCodeGoUsage(apiKey: string, options: FetchOptions = {}) {
  if (!apiKey.trim()) throw new Error("Missing OpenCode Go key")
  const data = await readJSON("https://opencode.ai/inference/go/v1/usage", options, {
    headers: { authorization: "Bearer " + apiKey },
  })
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
