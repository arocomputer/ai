// Interleave retries, key renewals, caller cancellation and normal turns on one client.
import { connect } from "@arocomputer/ai"
import assert from "node:assert/strict"
import { setTimeout as delay } from "node:timers/promises"
import { frame, listen } from "./server.ts"

const attempts = new Map<number, number>()
let renewals = 0,
  retries = 0,
  pending = 0
const server = await listen(async (req, res) => {
  const body: Buffer[] = []
  for await (const chunk of req) body.push(chunk)
  const id = Number(JSON.parse(Buffer.concat(body).toString()).messages[0].content)
  const n = (attempts.get(id) ?? 0) + 1
  attempts.set(id, n)
  if (n === 1 && id % 4 < 2) {
    res.writeHead(id % 4 === 0 ? 429 : 401, { "retry-after": "0" })
    res.end()
    return
  }
  res.writeHead(200, { "content-type": "text/event-stream", "x-request-id": String(id) })
  const data = Buffer.from(frame("🌍" + id))
  const cut = data.indexOf("🌍") + 1
  res.write(data.subarray(0, cut))
  await delay(id % 9)
  if (id % 4 === 2) {
    pending++
    res.once("close", () => pending--)
    res.write(data.subarray(cut))
  } else {
    res.end(Buffer.concat([data.subarray(cut), Buffer.from(frame("", true))]))
  }
})

const ai = connect({
  provider: "custom",
  model: "fixture",
  baseURL: server.baseURL,
  apiKey: async (renew) => {
    if (renew) renewals++
    return ""
  },
  retries: 1,
  timeout: 5000,
})

async function run(id: number) {
  const stop = new AbortController()
  const cancel = id % 4 === 2
  const input = {
    messages: [{ role: "user" as const, text: String(id) }],
    signal: stop.signal,
    onRetry: () => retries++,
  }
  const deltas: string[] = []
  let finished = false
  try {
    for await (const event of ai.stream(input)) {
      if (event.type === "text") {
        deltas.push(event.text)
        if (cancel) stop.abort()
      } else {
        assert.equal(event.response.requestId, String(id))
        assert.equal(event.response.message.text, "🌍" + id)
        assert.deepEqual(event.response.usage, { input: 12, output: 4, cached: 2 })
        finished = true
      }
    }
    assert.ok(!cancel)
  } catch (error) {
    if (!cancel || !(error instanceof Error) || error.name !== "AbortError") throw error
  }
  assert.equal(finished, !cancel)
  assert.deepEqual(deltas, ["🌍" + id])
  assert.equal(attempts.get(id), id % 4 < 2 ? 2 : 1)
}

try {
  for (let batch = 0; batch < 4; batch++)
    await Promise.all(Array.from({ length: 32 }, (_, i) => run(32 * batch + i)))
  assert.deepEqual([attempts.size, retries, renewals], [128, 32, 32])
  for (let i = 0; pending && i < 100; i++) await delay(10)
  assert.equal(pending, 0, "cancelled responses still open")
  console.log("128 turns at concurrency 32, all cancelled responses closed")
} finally {
  await server.close()
}
