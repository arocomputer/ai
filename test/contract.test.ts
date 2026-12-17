// The portable fixtures describe one turn and its interrupted counterpart.
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { test } from "node:test"
import { connect, type Protocol, type Request } from "../src/index.ts"
import { stream } from "./stream.ts"

const { request, expected } = JSON.parse(
  readFileSync(new URL("./fixtures/contract.json", import.meta.url), "utf8"),
)
type Case = { protocol: Protocol; path: string; limit: string; events: object[] }
const cases: Case[] = JSON.parse(readFileSync(new URL("./fixtures/turns.json", import.meta.url), "utf8"))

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
