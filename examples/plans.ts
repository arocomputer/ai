// Check the three Go windows before starting work that could exceed plan limits.
import { openCodeGoUsage } from "@arocomputer/ai"
import { keyFile } from "./key.ts"

const [flag, path, ...extra] = process.argv.slice(2)
if (flag !== undefined && (flag !== "--key-file" || !path || extra.length))
  throw new Error("Usage: plans.ts [--key-file /absolute/path]")
const key = path ? keyFile(path) : process.env.OPENCODE_API_KEY
if (!key) throw new Error("Set OPENCODE_API_KEY or pass --key-file with a private key file")
const usage = await openCodeGoUsage(key)
for (const [window, meter] of Object.entries(usage)) {
  const hours = Math.max(0, Date.parse(meter.resetsAt) - Date.now()) / 3_600_000
  console.log(window, 100 - meter.percent + "% left", "resets in", hours.toFixed(1) + "h", meter.status)
  if (meter.status === "rate-limited") process.exitCode = 2
}
