// The portable fixtures describe one turn and its interrupted counterpart.
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { test } from "node:test"
import { connect, type Protocol, type Request } from "../ts/index.ts"
import { stream } from "./stream.ts"

const { request, expected } = JSON.parse(
  readFileSync(new URL("../fixtures/contract.json", import.meta.url), "utf8"),
)
type Case = { protocol: Protocol; path: string; limit: string; events: object[] }
const cases: Case[] = JSON.parse(readFileSync(new URL("../fixtures/turns.json", import.meta.url), "utf8"))

for (const { protocol, path, limit, events } of cases) {
  test(`${protocol} reproduces the portable turn and rejects its truncated stream`, async () => {
    const { model, ...input }: Request = request
    let frames = events
    const client = connect({
      provider: "custom",
      baseURL: "https://example.invalid/v1",
      model,
      protocol,
      apiKey: "",
      fetch: async (url, init) => {
        assert.equal(new URL(url).pathname, path)
        assert.equal(JSON.parse(String(init.body))[limit], request.maxOutput)
        return stream(...frames)
      },
    })
    const deltas: string[] = []
    const { message, usage, incomplete } = await client.complete({ ...input, onText: (s) => deltas.push(s) })
    assert.equal(incomplete, undefined)
    assert.equal(deltas.join(""), expected.text)
    assert.deepEqual({ text: message.text, calls: message.calls, usage }, expected)
    frames = events.slice(0, -1)
    await assert.rejects(client.complete(input), /ended before/)
  })
}

type Boundary = {
  name: string
  protocol: Protocol
  events?: object[]
  chunks?: string[]
  expected: string
  noReplay?: boolean
  usageKnown?: boolean
  usage?: object
}
const boundaries: Boundary[] = JSON.parse(
  readFileSync(new URL("../fixtures/boundaries.json", import.meta.url), "utf8"),
)
for (const fixture of boundaries) {
  test(fixture.protocol + " / " + fixture.name, async () => {
    const { model, ...input } = request
    const client = connect({
      provider: "custom",
      baseURL: "https://example.invalid/v1",
      model,
      apiKey: "",
      protocol: fixture.protocol,
      fetch: async () =>
        fixture.chunks
          ? new Response(
              new ReadableStream({
                start(controller) {
                  for (const chunk of fixture.chunks!) controller.enqueue(new TextEncoder().encode(chunk))
                  controller.close()
                },
              }),
            )
          : stream(...fixture.events!),
    })
    const stop = new AbortController()
    const turn = client.complete({
      ...input,
      signal: stop.signal,
      onText: () => {
        if (fixture.expected === "cancelled") stop.abort()
      },
    })
    if (fixture.expected === "cancelled") return assert.rejects(turn, { name: "AbortError" })
    if (fixture.expected === "error") return assert.rejects(turn, { name: "ProviderError" })
    const reply = await turn
    if (fixture.noReplay) assert.equal(reply.message.native, undefined)
    if (fixture.usageKnown !== undefined) assert.equal(reply.usageKnown, fixture.usageKnown)
    if (fixture.usage) assert.deepEqual(reply.usage, fixture.usage)
    assert.equal(reply.outcome, fixture.expected)
    assert.equal(reply.message.calls.length, fixture.expected === "tools" ? 1 : 0)
    if (["refused", "paused", "truncated"].includes(fixture.expected)) assert.ok(reply.incomplete)
  })
}

type Replay = { protocol: Protocol; prefix: object[]; field: string; suffix: object[] }
const replays: Replay[] = JSON.parse(readFileSync(new URL("../fixtures/replay.json", import.meta.url), "utf8"))
for (const { protocol, prefix, field, suffix } of replays) {
  test(protocol + " replays the assistant and matched tool result", async () => {
    const { model, ...input } = request
    const frames = structuredClone(cases.find((c) => c.protocol === protocol)!.events)
    if (protocol === "anthropic") {
      for (const block of frames) if ("index" in block && typeof block.index === "number") block.index++
      frames.splice(1, 0, ...prefix)
    } else frames.unshift(...prefix)
    let sent: object[] = []
    const client = connect({
      provider: "custom",
      baseURL: "https://example.invalid/v1",
      model,
      apiKey: "",
      protocol,
      fetch: async (_, init) => {
        sent = JSON.parse(String(init.body))[field]
        return stream(...frames)
      },
    })
    const first = await client.complete(input)
    await client.complete({
      ...input,
      messages: [...input.messages, first.message, { role: "tool", id: "a", name: "lookup", output: "ok" }],
    })
    assert.deepEqual(sent.slice(1), suffix)
  })
}
