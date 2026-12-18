import assert from "node:assert/strict"
import { test } from "node:test"
import { overflowed, ProviderError, withRetries } from "../src/index.ts"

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

test("context overflow excludes unrelated field limits", () => {
  for (const message of [
    "Tool name is too long",
    "Schema exceeds the model's nesting limit",
    "Too many tokens in tool name",
  ])
    assert.equal(overflowed(new ProviderError(message, 400)), false)
  for (const message of [
    "prompt is too long: 34000 tokens",
    "maximum context length is 8192",
    "input exceeds the context window",
  ])
    assert.equal(overflowed(new ProviderError(message, 400)), true)
  assert.equal(overflowed(new ProviderError("", 400, "context_length_exceeded")), true)
})

test("quota exhaustion does not replay a request like a temporary rate limit", async () => {
  let attempts = 0
  const provider = withRetries({
    async complete() {
      attempts++
      throw new ProviderError("quota exhausted", 429, "insufficient_quota", 0)
    },
  })
  await assert.rejects(provider.complete({ model: "test", tools: [], messages: [], instructions: "" }), {
    code: "insufficient_quota",
  })
  assert.equal(attempts, 1)
})
