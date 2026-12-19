// Replay identical turns across reproducible network boundaries, including broken streams.
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { test } from "node:test"
import { connect, type Protocol } from "../ts/index.ts"

const { request, expected } = JSON.parse(
  readFileSync(new URL("../fixtures/contract.json", import.meta.url), "utf8"),
)
const fixtures: { protocol: Protocol; events: object[] }[] = JSON.parse(
  readFileSync(new URL("../fixtures/turns.json", import.meta.url), "utf8"),
)

function split(events: object[], seed: number, mode: number) {
  const next = (n: number) => {
    seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0
    return Math.floor((seed / 2 ** 32) * n)
  }
  const frames = events.map((event) => {
    const newline = ["\n", "\r", "\r\n"][next(3)]
    return ": keepalive" + newline + "data: " + JSON.stringify(event) + newline + newline
  })
  const bytes = new TextEncoder().encode(frames.join(""))
  if (mode === 2) bytes[next(bytes.length - 4)] = 0xff
  const end = mode === 1 ? next(bytes.length - 3) : bytes.length
  return new Response(
    new ReadableStream({
      start(controller) {
        for (let i = 0; i < end;) {
          const j = Math.min(i + 1 + next(63), end)
          controller.enqueue(bytes.subarray(i, j))
          i = j
        }
        controller.close()
      },
    }),
  )
}

for (const { protocol, events } of fixtures) {
  test(protocol + " preserves calls across chunk splits and rejects truncation or corruption", async () => {
    let seed = 1
    const ai = connect({
      provider: "custom",
      protocol,
      baseURL: "https://example.invalid",
      model: request.model,
      apiKey: "",
      fetch: async () => split(events, seed, seed % 3),
    })
    for (; seed <= 1200; seed++) {
      const label = protocol + " seed " + seed
      let text = ""
      const turn = ai.complete({ ...request, onText: (s: string) => (text += s) })
      if (seed % 3 !== 0) {
        await assert.rejects(turn, { name: "ProviderError" }, label)
      } else {
        const reply = await turn
        assert.equal(text, expected.text, label)
        assert.deepEqual(reply.message.calls, expected.calls, label)
        assert.deepEqual(reply.usage, expected.usage, label)
      }
    }
  })
}
