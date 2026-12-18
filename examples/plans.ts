// Check the three Go windows before starting work that could exceed plan limits.
import { openCodeGoUsage } from "@arocomputer/ai"

const key = process.env.OPENCODE_API_KEY
if (!key) throw new Error("Set OPENCODE_API_KEY to your own Go key")
const usage = await openCodeGoUsage(key)
for (const [window, meter] of Object.entries(usage)) {
  const hours = Math.max(0, Date.parse(meter.resetsAt) - Date.now()) / 3_600_000
  console.log(window, 100 - meter.percent + "% left", "resets in", hours.toFixed(1) + "h", meter.status)
  if (meter.status === "rate-limited") process.exitCode = 2
}
