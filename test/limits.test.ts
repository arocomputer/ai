// Check cancellation at credential, transport, stream and retry boundaries.
import assert from "node:assert/strict"
import { test } from "node:test"
import { connect, ProviderError, type Stats } from "../ts/index.ts"
import { responses, retry } from "../ts/protocols/index.ts"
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
  await assert.rejects(client.generate({ ...input, signal: AbortSignal.abort() }), { name: "AbortError" })
  assert.deepEqual(state, [])
  await assert.rejects(client.generate({ ...input, signal: stop.signal }), { name: "AbortError" })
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
  await assert.rejects(client.generate({ ...input, signal: abort.signal, onText: () => abort.abort() }), {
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
  await assert.rejects(client.generate(input), { code: "request_limit" })
  assert.equal(touched, false)
})

for (const kind of ["event", "response", "error"] as const) {
  test(kind + " overflow closes the body and skips transient retries", async () => {
    let cancelled = false,
      attempts = 0
    const client = retry(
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
    await assert.rejects(client.generate(input), { code: kind + "_limit" })
    assert.ok(cancelled)
    assert.equal(attempts, 1)
  })
}

test("request ID, reported model, timing, bytes and explicit zero usage survive renewal", async () => {
  let stats: Stats | undefined
  let attempts = 0
  const client = connect("openai/alias", {
    key: async () => "test",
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
  const r = await client.generate({
    messages: input.messages,
    onStats: (d) => {
      stats = d
    },
  })
  assert.equal(r.model, "actual")
  assert.equal(r.requestId, "req-demo")
  assert.deepEqual(r.usage, { input: 0, output: 0, cached: 0 })
  assert.ok(stats && stats.requests === 2 && stats.sent > 0 && stats.received > 7)
  assert.ok(stats.firstText !== undefined && stats.firstText <= stats.elapsed)
  const missing = await responses({ ...endpoint, fetch: async () => stream(completed) }).generate(input)
  assert.equal(missing.usage, undefined)
})

test("abort during retry backoff cannot start another attempt", async () => {
  const stop = new AbortController()
  let calls = 0
  const client = retry(
    {
      async generate() {
        calls++
        throw new ProviderError("busy", { status: 503 })
      },
    },
  )
  const onRetry = () => void setTimeout(() => stop.abort(), 0)
  await assert.rejects(client.generate({ ...input, signal: stop.signal, onRetry }), { name: "AbortError" })
  assert.equal(calls, 1)
})

test("zero Retry-After cannot cause an unlimited retry loop", async () => {
  let count = 0
  const client = retry(
    responses({
      ...endpoint,
      fetch: async () => {
        count++
        return new Response("busy", { status: 429, headers: { "retry-after": "0" } })
      },
    }),
  )
  await assert.rejects(client.generate(input), { status: 429 })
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
  await assert.rejects(client.generate({ ...input, signal: stop.signal }), { name: "AbortError" })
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
  await assert.rejects(client.generate(input), { code: "event_limit" })
})

test("malformed Retry-After numbers cannot override backoff as dates", async () => {
  const server = responses({
    ...endpoint,
    fetch: async () => new Response("busy", { status: 503, headers: { "retry-after": "0.5" } }),
  })
  await assert.rejects(server.generate(input), { status: 503, wait: undefined })
})

test("an error body cut off midway keeps its status and Retry-After", async () => {
  const server = responses({
    ...endpoint,
    fetch: async () =>
      new Response(
        new ReadableStream({
          start: (body) => body.enqueue(new TextEncoder().encode('{"error":')),
          pull: (body) => body.error(new Error("disconnected")),
        }),
        { status: 429, headers: { "retry-after": "120" } },
      ),
  })
  await assert.rejects(server.generate(input), { status: 429, wait: 120_000 })
})
test("cancelling one wait for a shared renewal leaves the other turn intact", async () => {
  const both = Promise.withResolvers<void>()
  const renewed = Promise.withResolvers<string>()
  const stop = new AbortController()
  let waiting = 0
  let sends = 0
  const client = responses({
    ...endpoint,
    key: async (refresh) => {
      if (!refresh) return "expired"
      if (++waiting === 2) both.resolve()
      return renewed.promise
    },
    fetch: async (_, init) => {
      sends++
      const key = new Headers(init.headers).get("authorization")
      if (key === "Bearer expired") return new Response("", { status: 401 })
      assert.equal(key, "Bearer renewed")
      return stream(completed)
    },
  })
  const one = client.generate({ ...input, signal: stop.signal })
  const two = client.generate(input)
  await both.promise
  stop.abort()
  await assert.rejects(one, { name: "AbortError" })
  renewed.resolve("renewed")
  assert.equal((await two).outcome, "text")
  assert.equal(sends, 3)
})

test("a failed renewal never sends a second request with the rejected key", async () => {
  let sends = 0
  const client = retry(
    responses({
      ...endpoint,
      key: async (refresh) => {
        if (refresh) throw new Error("sign in again")
        return "expired"
      },
      fetch: async () => {
        sends++
        return new Response("", { status: 401 })
      },
    }),
  )
  await assert.rejects(client.generate(input), /sign in again/)
  assert.equal(sends, 1)
})
