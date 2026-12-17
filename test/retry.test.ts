import assert from "node:assert/strict"
import { test } from "node:test"
import { ProviderError, withRetries } from "../src/index.ts"

test("an interruption after visible text cannot duplicate a streamed prefix", async () => {
  const output: string[] = []
  const client = withRetries(
    {
      async complete(req) {
        req.onText?.("once")
        throw new ProviderError("connection lost", 503, "", 0)
      },
    },
    () => assert.fail("unexpected replay"),
  )
  const turn = client.complete({
    model: "fixture",
    instructions: "",
    messages: [],
    tools: [],
    onText: (s) => output.push(s),
  })
  await assert.rejects(turn, /connection lost/)
  assert.deepEqual(output, ["once"])
})
