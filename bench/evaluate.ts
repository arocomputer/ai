// Run only against an explicitly selected loopback server. Output contains no prompts or completions.
import { connect, type ProbeCheck, type ProbeResult } from "@arocomputer/ai"

const { MODEL, AI_PORT, PROTOCOL = "chat", REPEATS = "3", CONTEXT_WORDS = "512" } = process.env
const [provider, ...extra] = process.argv.slice(2)
if ((provider !== "llama.cpp" && provider !== "custom") || extra.length)
  throw new Error("Choose llama.cpp or custom")
if (!MODEL || !MODEL.trim()) throw new Error("Set MODEL to a local model ID")
if (PROTOCOL !== "chat" && PROTOCOL !== "responses" && PROTOCOL !== "anthropic")
  throw new Error("Set PROTOCOL to chat, responses or anthropic")
const port = AI_PORT ?? (provider === "llama.cpp" ? "8080" : "")
if (!/^\d+$/.test(port) || +port < 1 || +port > 65535) throw new Error("Invalid AI_PORT")
if (!/^([1-9]|10)$/.test(REPEATS)) throw new Error("REPEATS must be between 1 and 10")

if (!/^\d+$/.test(CONTEXT_WORDS) || +CONTEXT_WORDS < 1 || +CONTEXT_WORDS > 16384)
  throw new Error("CONTEXT_WORDS must be between 1 and 16384")

const ai = connect({
  provider,
  model: MODEL,
  apiKey: "",
  baseURL: "http://127.0.0.1:" + port + "/v1",
  protocol: PROTOCOL,
  timeout: 90000,
})

const runs: Partial<Record<ProbeCheck, ProbeResult>>[] = []
for (let index = 0; index < Number(REPEATS); index++) {
  const run = await ai.probe({
    streaming: true,
    instructions: true,
    tools: true,
    structured: true,
    multiTurn: true,
    recovery: true,
    context: +CONTEXT_WORDS,
  })
  runs.push(run)
  for (const [key, result] of Object.entries(run)) {
    console.error(index + 1, key, result.status, result.reason ?? "", Math.round(result.elapsedMs) + "ms")
    if (result.status !== "pass") process.exitCode = 1
  }
}
console.log(
  JSON.stringify(
    {
      model: MODEL,
      provider,
      protocol: PROTOCOL,
      runtime: process.version,
      contextWords: +CONTEXT_WORDS,
      peakClientKiB: process.resourceUsage().maxRSS,
      runs,
    },
    null,
    2,
  ),
)
