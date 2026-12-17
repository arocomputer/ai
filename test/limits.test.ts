// Check cancellation at credential, transport, stream and retry boundaries.
import assert from "node:assert/strict"
import { test } from "node:test"
import { connect, responses, withRetries, ProviderError, type Diagnostics } from "../src/index.ts"
import { stream } from "./stream.ts"

const input = {
  model: "fixture",
  instructions: "",
  tools: [],
  messages: [{ role: "user" as const, text: "🌏" }],
}
const endpoint = { baseURL: "https://example.invalid/v1", key: "" }
const completed = { type: "response.completed", response: { status: "completed" } }

test("pre-abort skips credentials and abort before renewal skips a second request", async () => {
  const state: string[] = []
  const stop = new AbortController()
  const client = responses({
    ...endpoint,
    key: async (renew) => {
      state.push(renew ? "renew" : "key")
      return "fake"
    },
    fetch: async () => {
      state.push("send")
      stop.abort()
      return new Response("", { status: 401 })
    },
  })
  await assert.rejects(client.complete({ ...input, signal: AbortSignal.abort() }), { name: "AbortError" })
  assert.deepEqual(state, [])
  await assert.rejects(client.complete({ ...input, signal: stop.signal }), { name: "AbortError" })
  assert.deepEqual(state, ["key", "send"])
})

test("abort cancels a pending stream read even with a custom transport", async () => {
  const abort = new AbortController()
  let cancelled = false
  const client = responses({
    ...endpoint,
    fetch: async () =>
      new Response(
        new ReadableStream({
          start(c) {
            c.enqueue(
              new TextEncoder().encode('data: {"type":"response.output_text.delta","delta":"hi"}\n\n'),
            )
          },
          cancel() {
            cancelled = true
          },
        }),
      ),
  })
  await assert.rejects(client.complete({ ...input, signal: abort.signal, onText: () => abort.abort() }), {
    name: "AbortError",
  })
  assert.equal(cancelled, true)
})

test("a request over budget stops before looking up a credential", async () => {
  let touched = false
  const client = responses({
    ...endpoint,
    limits: { request: 10 },
    key: async () => {
      touched = true
      return ""
    },
    fetch: async () => stream(completed),
  })
  await assert.rejects(client.complete(input), { code: "request_limit" })
  assert.equal(touched, false)
})

for (const kind of ["event", "response", "error"] as const) {
  test(kind + " overflow closes the body and skips transient retries", async () => {
    let cancelled = false,
      attempts = 0
    const client = withRetries(
      responses({
        ...endpoint,
        limits: { [kind]: 8 },
        fetch: async () => {
          attempts++
          return new Response(
            new ReadableStream({
              start(c) {
                c.enqueue(new TextEncoder().encode("data: 12345"))
              },
              cancel() {
                cancelled = true
              },
            }),
            { status: kind === "error" ? 503 : 200 },
          )
        },
      }),
    )
    await assert.rejects(client.complete(input), { code: kind + "_limit" })
    assert.ok(cancelled)
    assert.equal(attempts, 1)
  })
}

test("request ID, reported model, timing, bytes and explicit zero usage survive renewal", async () => {
  let stats: Diagnostics | undefined
  let attempts = 0
  const client = connect({
    provider: "openai",
    apiKey: async () => "test",
    model: "alias",
    fetch: async () => {
      if (!attempts++) return new Response("expired", { status: 401 })
      const res = stream(
        { type: "response.output_text.delta", delta: "Hello" },
        {
          type: "response.output_item.done",
          item: { type: "message", content: [{ type: "output_text", text: "Hello" }] },
        },
        {
          type: "response.completed",
          response: { model: "actual", usage: { input_tokens: 0, output_tokens: 0 } },
        },
      )
      res.headers.set("x-request-id", "req-demo")
      return res
    },
  })
  const r = await client.complete({
    messages: input.messages,
    onDiagnostics: (d) => {
      stats = d
    },
  })
  assert.equal(r.model, "actual")
  assert.equal(r.requestId, "req-demo")
  assert.equal(r.usageKnown, true)
  assert.ok(stats && stats.requests === 2 && stats.requestBytes > 0 && stats.responseBytes > 7)
  assert.ok(stats.firstTextMs !== undefined && stats.firstTextMs <= stats.elapsedMs)
  const missing = await responses({ ...endpoint, fetch: async () => stream(completed) }).complete(input)
  assert.equal(missing.usageKnown, false)
})

test("abort during retry backoff cannot start another attempt", async () => {
  const stop = new AbortController()
  let calls = 0
  const client = withRetries(
    {
      async complete() {
        calls++
        throw new ProviderError("busy", 503)
      },
    },
    () => setTimeout(() => stop.abort(), 0),
  )
  await assert.rejects(client.complete({ ...input, signal: stop.signal }), { name: "AbortError" })
  assert.equal(calls, 1)
})

test("zero Retry-After cannot cause an unlimited retry loop", async () => {
  let count = 0
  const client = withRetries(
    responses({
      ...endpoint,
      fetch: async () => {
        count++
        return new Response("busy", { status: 429, headers: { "retry-after": "0" } })
      },
    }),
  )
  await assert.rejects(client.complete(input), { status: 429 })
  assert.equal(count, 4)
})

test("abort stops waiting for a pending credential", async () => {
  const stop = new AbortController()
  const client = responses({
    ...endpoint,
    key: async () => {
      stop.abort()
      return new Promise<string>(() => {})
    },
  })
  await assert.rejects(client.complete({ ...input, signal: stop.signal }), { name: "AbortError" })
})

test("event limits include CRLF bytes even across reads", async () => {
  const data = ": first\r\n: second\r\ndata: " + JSON.stringify(completed) + "\r\n\r\n"
  const client = responses({
    ...endpoint,
    limits: { event: data.length - 3 },
    fetch: async () =>
      new Response(
        new ReadableStream({
          start(controller) {
            for (const byte of new TextEncoder().encode(data)) controller.enqueue(Uint8Array.of(byte))
            controller.close()
          },
        }),
      ),
  })
  await assert.rejects(client.complete(input), { code: "event_limit" })
})

test("malformed Retry-After numbers cannot override backoff as dates", async () => {
  const server = responses({
    ...endpoint,
    fetch: async () => new Response("busy", { status: 503, headers: { "retry-after": "0.5" } }),
  })
  await assert.rejects(server.complete(input), { status: 503, retryAfter: undefined })
})
