// Check the three Go windows before starting work that could exceed plan limits.
import * as opencode from "@arocomputer/ai/opencode"
import { keyFile } from "./key.ts"

const [flag, path, ...extra] = process.argv.slice(2)
if (flag !== undefined && ((flag !== "--key-file" && flag !== "--auth-file") || !path || extra.length))
  throw new Error("Usage: plans.ts [--auth-file /path/to/auth.json | --key-file /path/to/key]")
const key = path ? keyFile(path, flag === "--auth-file" ? "opencode-go" : undefined) : process.env.OPENCODE_API_KEY
if (!key) throw new Error("Set OPENCODE_API_KEY or pass --auth-file or --key-file")
const windows = await opencode.usage(key)
for (const [window, meter] of Object.entries(windows)) {
  const hours = Math.max(0, Date.parse(meter.resetsAt) - Date.now()) / 3_600_000
  console.log(window, 100 - meter.percent + "% left", "resets in", hours.toFixed(1) + "h", meter.status)
  if (meter.status === "rate-limited") process.exitCode = 2
}
