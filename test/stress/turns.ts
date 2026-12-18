// Sample retained memory with idle pooled connections after equal blocks of work.
import { connect, type Message } from "@arocomputer/ai"
import assert from "node:assert/strict"
import { getActiveResourcesInfo } from "node:process"
import { setTimeout as delay } from "node:timers/promises"
import { frame, listen } from "../integration/server.ts"

if (!global.gc) throw new Error("Run node --expose-gc test/stress/turns.ts")
const gc = global.gc
const total = Number(process.argv[2] ?? 10000)
if (!Number.isSafeInteger(total) || total <= 0 || total % 1000)
  throw new Error("Use a positive multiple of 1000")
const body = frame("hello ") + frame("world", true)
const server = await listen((req, res) => {
  req.resume()
  res.setHeader("content-type", "text/event-stream")
  res.end(body)
})
const ai = connect({
  provider: "custom",
  baseURL: server.baseURL,
  model: "fixture",
  apiKey: "",
  timeout: 5000,
  firstByteTimeout: 2000,
  idleTimeout: 2000,
})

async function run(n: number) {
  let messages: Message[] = []
  for (let i = 0; i < n; i++) {
    if (i % 100 === 0) messages = []
    messages.push({ role: "user", text: "turn " + i })
    const result = await ai.complete({ messages })
    assert.equal(result.message.text, "hello world")
    messages.push(result.message)
  }
}

async function sample(turns: number) {
  await delay(50)
  gc()
  await delay(20)
  gc()
  const { heapUsed, rss } = process.memoryUsage()
  const active = getActiveResourcesInfo()
  return {
    turns,
    heapMiB: +(heapUsed / 2 ** 20).toFixed(2),
    rssMiB: +(rss / 2 ** 20).toFixed(2),
    timers: active.filter((x) => x === "Timeout").length,
    sockets: active.filter((x) => x === "TCPSocketWrap").length,
  }
}

try {
  await run(1000)
  const baseline = await sample(0)
  console.log(baseline)
  for (let count = 1000; count <= total; count += 1000) {
    await run(1000)
    const current = await sample(count)
    console.log(current)
    assert.ok(
      current.timers <= baseline.timers + 2 && current.sockets <= baseline.sockets + 2,
      "resources accumulating",
    )
  }
} finally {
  await server.close()
}
