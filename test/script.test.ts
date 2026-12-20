// The scripted model must produce turns the real client accepts, in every protocol.
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { test } from "node:test"
import { connect, type Call, type Outcome, type Usage } from "../ts/index.ts"
import { script, type Step } from "../ts/script.ts"
import { read } from "./stream.ts"

type Row = {
  name: string
  step: Step
  expected: { outcome: Outcome; text: string; calls: Call[]; usage: Usage | null } | { status: number; code: string }
}
const rows: Row[] = JSON.parse(readFileSync(new URL("../fixtures/script.json", import.meta.url), "utf8"))
const messages = [{ role: "user" as const, text: "hello" }]

for (const protocol of ["responses", "chat", "anthropic"] as const)
  for (const { name, step, expected } of rows)
    test(`script / ${protocol} / ${name}`, async () => {
      const ai = connect("openai/test", { key: "test", protocol, fetch: script(step) })
      if ("status" in expected) return assert.rejects(ai.generate({ messages }), expected)
      const { text, reply } = await read(ai, { messages })
      assert.equal(text, expected.text)
      const { outcome, calls, usage = null } = reply
      assert.deepEqual({ outcome, text: reply.text, calls, usage }, expected)
    })

test("a script answers in order, records requests without keys and fails once it ends", async () => {
  const model = script({ status: 503 }, { calls: [{ name: "port", arguments: { service: "web" } }] }, "4173")
  const ai = connect("openai/test", { key: "secret", retries: 1, fetch: model })
  const first = await ai.generate({ messages })
  assert.deepEqual(first.calls, [{ id: "call_1", name: "port", arguments: '{"service":"web"}' }])
  assert.equal((await ai.generate({ messages })).text, "4173")
  assert.equal(model.requests.length, 3)
  assert.equal(model.requests[2].body.model, "test")
  assert.doesNotMatch(JSON.stringify(model.requests), /secret/)
  await assert.rejects(ai.generate({ messages }), { status: 400, code: "script_ended" })
})