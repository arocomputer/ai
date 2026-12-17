import { openCodeGoUsage } from "@arocomputer/ai"

const key = process.env.OPENCODE_API_KEY
if (!key) throw new Error("Set OPENCODE_API_KEY to your own Go key")
const usage = await openCodeGoUsage(key)
for (const [window, meter] of Object.entries(usage))
  console.log(window, meter.percent + "% used", meter.status, "resets", meter.resetsAt)
