// Compare sequential turns with fetch draining the same body over loopback.
import assert from "node:assert/strict"
import { frame, listen } from "../test/integration/server.ts"

const start = performance.now()
const { connect } = await import("@arocomputer/ai")
const importMs = performance.now() - start
const response = frame("hello ") + frame("world", true)
const server = await listen((req, res) => {
  req.resume()
  res.setHeader("content-type", "text/event-stream")
  res.end(response)
})
const ai = connect({ provider: "custom", baseURL: server.baseURL, model: "fixture", apiKey: "" })
const prompt = "say hello"

async function client() {
  let text = ""
  for await (const event of ai.stream({ messages: [{ role: "user", text: prompt }] })) {
    if (event.type === "text") text += event.text
    else assert.equal(event.response.message.text, "hello world")
  }
  assert.equal(text, "hello world")
}

async function raw() {
  const res = await fetch(server.baseURL + "/chat/completions", {
    method: "POST",
    redirect: "error",
    headers: {
      "content-type": "application/json",
      accept: "text/event-stream",
      "user-agent": "arocomputer-ai",
    },
    body: JSON.stringify({
      model: "fixture",
      messages: [{ role: "user", content: prompt }],
      stream: true,
      stream_options: { include_usage: true },
    }),
  })
  assert.equal(await res.text(), response)
}

async function time(run: () => Promise<void>) {
  const before = performance.now()
  await run()
  return performance.now() - before
}

function summary(times: number[]) {
  times.sort((a, b) => a - b)
  return {
    medianMs: +times[Math.floor(times.length / 2)].toFixed(3),
    p95Ms: +times[Math.ceil(times.length * 0.95) - 1].toFixed(3),
    turnsPerSecond: Math.round((1000 * times.length) / times.reduce((a, b) => a + b, 0)),
  }
}

try {
  const firstMs = await time(client)
  const fetchTimes: number[] = [],
    aiTimes: number[] = []
  for (let i = 0; i < 1100; i++) {
    const a = i % 2 === 0 ? raw : client
    const b = i % 2 === 0 ? client : raw
    for (const run of [a, b]) {
      const elapsed = await time(run)
      if (i >= 100) (run === raw ? fetchTimes : aiTimes).push(elapsed)
    }
  }
  const fetchStats = summary(fetchTimes),
    aiStats = summary(aiTimes)
  console.log({
    importMs: +importMs.toFixed(2),
    firstMs: +firstMs.toFixed(2),
    fetch: fetchStats,
    ai: aiStats,
    medianDifferenceMs: +(aiStats.medianMs - fetchStats.medianMs).toFixed(3),
  })
} finally {
  await server.close()
}
