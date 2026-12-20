import assert from "node:assert/strict"
import { test } from "node:test"
import { overflowed, ProviderError } from "../ts/index.ts"
import { retry } from "../ts/protocols/index.ts"

test("an interruption after visible text cannot duplicate a streamed prefix", async () => {
  const output: string[] = []
  const client = retry(
    {
      async generate(req) {
        req.onText?.("once")
        throw new ProviderError("connection lost", { status: 503, wait: 0 })
      },
    },
  )
  const turn = client.generate({
    model: "fixture",
    instructions: "",
    messages: [],
    tools: [],
    onText: (s) => output.push(s),
    onRetry: () => assert.fail("unexpected replay"),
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
    assert.equal(overflowed(new ProviderError(message, { status: 400 })), false)
  for (const message of [
    "prompt is too long: 34000 tokens",
    "maximum context length is 8192",
    "input exceeds the context window",
  ])
    assert.equal(overflowed(new ProviderError(message, { status: 400 })), true)
  assert.equal(overflowed(new ProviderError("", { status: 400, code: "context_length_exceeded" })), true)
})

test("quota exhaustion does not replay a request like a temporary rate limit", async () => {
  let attempts = 0
  const provider = retry({
    async generate() {
      attempts++
      throw new ProviderError("quota exhausted", { status: 429, code: "insufficient_quota", wait: 0 })
    },
  })
  await assert.rejects(provider.generate({ model: "test", tools: [], messages: [], instructions: "" }), {
    code: "insufficient_quota",
  })
  assert.equal(attempts, 1)
})
