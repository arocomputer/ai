import assert from "node:assert/strict"
import { test } from "node:test"
import { inspect } from "node:util"
import { connect, decode, ProviderError, tool, type Stats, type RetryEvent } from "../ts/index.ts"
import { read, stream } from "./stream.ts"

const settings = { key: "fixture" }
const turn = { messages: [{ role: "user" as const, text: "hello" }] }
const delta = { type: "response.output_text.delta", delta: "Hello" }
const final = {
  type: "response.completed",
  response: {
    status: "completed",
    output: [{ type: "message", content: [{ type: "output_text", text: "Hello" }] }],
    usage: { input_tokens: 10, output_tokens: 2 },
  },
}

test("connected retries report waits and produce one final streamed turn", async () => {
  const retries: RetryEvent[] = []
  const stats: Stats[] = []
  let n = 0
  const client = connect("openai/fixture", {
    ...settings,
    retries: 1,
    fetch: async () =>
      n++
        ? stream(delta, final)
        : new Response('{"error":{"code":"busy"}}', { status: 429, headers: { "retry-after": "0" } }),
  })
  const texts: string[] = []
  const live = client.stream({
    ...turn,
    onRetry: (e) => retries.push(e),
    onStats: (d) => stats.push(d),
  })
  for await (const text of live) texts.push(text)
  assert.deepEqual(retries, [{ attempt: 1, wait: 0, status: 429, code: "busy" }])
  assert.equal(stats.length, 2)
  assert.equal(stats[0].speed, undefined)
  assert.ok(stats[1].speed! > 0)
  assert.deepEqual(texts, ["Hello"])
  assert.equal((await live.reply).text, "Hello")
})

test("setup mistakes fail in connect and say how to fix them", () => {
  const unset = undefined as unknown as string
  assert.throws(() => connect("openai/fixture", { ...settings, key: unset }), /Set key for openai/)
  assert.throws(() => connect(`openai/${undefined}`, settings), /Name a provider and model/)
  assert.throws(() => connect("opena/fixture" as "openai/fixture", { ...settings }), /"opena"\. Use openai, chatgpt/)
})

test("printing an error leaves out what the provider said", () => {
  const error = new ProviderError("HTTP 400", { status: 400, detail: "Bad prompt: my secret plan" })
  assert.equal(error.detail, "Bad prompt: my secret plan")
  assert.doesNotMatch(inspect(error) + JSON.stringify(error), /secret/)
})
test("backoff without Retry-After stays between half and all of the planned wait", async () => {
  const stop = new AbortController()
  let wait = 0
  const client = connect("openai/fixture", { ...settings, retries: 1, fetch: async () => new Response("", { status: 503 }) })
  const pending = client.generate({
    ...turn,
    signal: stop.signal,
    onRetry: (event) => {
      wait = event.wait
      stop.abort()
    },
  })
  await assert.rejects(pending)
  assert.ok(wait >= 500 && wait <= 1000, String(wait))
})

test("a streamed prefix is delivered once, even when the connection is interrupted", async () => {
  let calls = 0
  const client = connect("openai/fixture", {
    ...settings,
    retries: 2,
    fetch: async () => {
      calls++
      return stream(delta)
    },
  })
  const events = client.stream(turn)
  assert.equal((await events.next()).value, "Hello")
  await assert.rejects(events.next(), { code: "stream_interrupted" })
  assert.equal(calls, 1)
})

test("breaking iteration cancels a pending body read", async () => {
  let cancelled = false
  const client = connect("openai/fixture", {
    ...settings,
    fetch: async () =>
      new Response(
        new ReadableStream({
          start(c) {
            c.enqueue(new TextEncoder().encode("data: " + JSON.stringify(delta) + "\n\n"))
          },
          cancel() {
            cancelled = true
          },
        }),
      ),
  })
  const live = client.stream(turn)
  for await (const text of live) {
    assert.equal(text, "Hello")
    break
  }
  assert.equal(cancelled, true)
  await assert.rejects(live.reply, { name: "AbortError" })
})

test("a stream's reply resolves without reading the text, and its failure needs no handler", async () => {
  const client = connect("openai/fixture", { ...settings, fetch: async () => stream(delta, final) })
  assert.equal((await client.stream(turn).reply).text, "Hello")
  const unhandled: unknown[] = []
  const record = (error: unknown) => unhandled.push(error)
  process.on("unhandledRejection", record)
  const broken = connect("openai/fixture", { ...settings, fetch: async () => stream(delta) })
  await assert.rejects(async () => {
    for await (const _ of broken.stream(turn));
  }, { code: "stream_interrupted" })
  await new Promise((resolve) => setImmediate(resolve))
  process.off("unhandledRejection", record)
  assert.deepEqual(unhandled, [])
})
test("the overall deadline bounds retry waits and credential lookup", async () => {
  const stuck = connect("openai/fixture", {
    ...settings,
    timeout: 35,
    key: async () => new Promise<string>(() => {}),
    fetch: async () => assert.fail(),
  })
  await assert.rejects(stuck.generate(turn), { name: "TimeoutError" })
  let calls = 0
  const client = connect("openai/fixture", {
    ...settings,
    timeout: 35,
    retries: 1,
    fetch: async () => {
      calls++
      return new Response("", { status: 503 })
    },
  })
  await assert.rejects(client.generate(turn), { name: "TimeoutError" })
  assert.equal(calls, 1)
})

test("first byte covers pending headers and empty chunks, idle starts on data", async () => {
  const pending = connect("openai/fixture", {
    ...settings,
    timeout: { firstByte: 30 },
    fetch: async () => new Promise<Response>(() => {}),
  })
  await assert.rejects(pending.generate(turn), { code: "first_byte_timeout" })
  for (const [data, code] of [
    ["", "first_byte_timeout"],
    [": ping\n\n", "idle_timeout"],
  ]) {
    let cancelled = false
    const client = connect("openai/fixture", {
      ...settings,
      timeout: { firstByte: 40, idle: 30 },
      fetch: async () =>
        new Response(
          new ReadableStream({
            start(c) {
              c.enqueue(new TextEncoder().encode(data))
            },
            cancel() {
              cancelled = true
            },
          }),
        ),
    })
    await assert.rejects(client.generate(turn), { code })
    assert.ok(cancelled)
  }
})

test("all protocols classify premature EOF as transient and malformed frames as permanent", async () => {
  for (const protocol of ["chat", "responses", "anthropic"] as const) {
    const controller = new AbortController()
    const client = connect("openai/fixture", { ...settings, protocol, retries: 1, fetch: async () => new Response("") })
    let retry: RetryEvent | undefined
    await assert.rejects(
      client.generate({
        ...turn,
        signal: controller.signal,
        onRetry(e) {
          retry = e
          controller.abort()
        },
      }),
      { name: "AbortError" },
    )
    assert.equal(retry?.code, "stream_interrupted")
    let calls = 0
    const bad = connect("openai/fixture", {
      ...settings,
      protocol,
      retries: 1,
      fetch: async () => {
        calls++
        return new Response("data: [bad]\n\n")
      },
    })
    await assert.rejects(bad.generate(turn), { name: "ProviderError" })
    assert.equal(calls, 1)
  }
})

test("cancelling a paused iterator hides any buffered tool result", async () => {
  const stop = new AbortController()
  const read = Promise.withResolvers<void>()
  const ai = connect("openai/fixture", {
    ...settings,
    fetch: async () =>
      stream(delta, {
        type: "response.completed",
        response: {
          status: "completed",
          output: [{ type: "function_call", name: "port", call_id: "p", arguments: "{}" }],
        },
      }),
  })
  const events = ai.stream({ ...turn, signal: stop.signal, onStats: () => read.resolve() })
  assert.equal((await events.next()).value, "Hello")
  await read.promise
  stop.abort()
  await assert.rejects(events.next(), { name: "AbortError" })
})

test("a late response from a transport ignoring cancellation releases the unread body", async () => {
  const headers = Promise.withResolvers<Response>()
  const sent = Promise.withResolvers<void>()
  const stop = new AbortController()
  let cancelled = false
  const ai = connect("openai/fixture", {
    ...settings,
    fetch() {
      sent.resolve()
      return headers.promise
    },
  })
  const result = ai.generate({ ...turn, signal: stop.signal })
  await sent.promise
  stop.abort()
  await assert.rejects(result, { name: "AbortError" })
  headers.resolve(
    new Response(
      new ReadableStream({
        cancel() {
          cancelled = true
        },
      }),
    ),
  )
  await headers.promise
  assert.ok(cancelled)
})

test("Messages streams initial block text before subsequent deltas", async () => {
  const ai = connect("anthropic/fixture", {
    ...settings,
    fetch: async () =>
      stream(
        { type: "content_block_start", index: 0, content_block: { type: "text", text: "Hello" } },
        { type: "content_block_delta", index: 0, delta: { type: "text_delta", text: " world" } },
        { type: "content_block_stop", index: 0 },
        { type: "message_delta", delta: { stop_reason: "end_turn" } },
        { type: "message_stop" },
      ),
  })
  const { text, reply } = await read(ai, turn)
  assert.equal(text, "Hello world")
  assert.equal(reply.text, text)
})

test("closing a stream before reading it cancels the request", async () => {
  let cancelled = false
  const body = new ReadableStream({ cancel: () => void (cancelled = true) })
  const client = connect("custom/m", {
    baseURL: "https://example.invalid/v1",
    key: "",
    fetch: async () => new Response(body),
  })
  const stream = client.stream({ messages: [{ role: "user", text: "hello" }] })
  await new Promise((ok) => setTimeout(ok))
  assert.deepEqual(await stream.return(), { value: undefined, done: true })
  await assert.rejects(stream.reply, { name: "AbortError" })
  assert.equal(cancelled, true)
})

test("a stream closed with an error cancels the request and passes the error on", async () => {
  const pending = { ...settings, fetch: () => new Promise<Response>(() => {}) }
  for (const close of ["return", "throw"] as const) {
    const stream = connect("openai/m", pending).stream(turn)
    const error = new Error("cleanup failed")
    await assert.rejects(close === "throw" ? stream.throw(error) : stream.return(Promise.reject(error)), error)
    await assert.rejects(stream.reply, { name: "AbortError" })
  }
})

test("typed tools reject ambiguous arguments, unknown tools and invalid values before returning a batch", () => {
  const lookup = tool({
    name: "lookup",
    description: "Look up the port",
    schema: { type: "object" },
    parse(v) {
      if (!v || typeof v !== "object" || !("port" in v) || typeof v.port !== "number")
        throw new Error("Expected port")
      return v.port
    },
  })
  const other = tool({ name: "stop", description: "Stop", schema: {}, parse: () => true })
  const call = { id: "one", name: "lookup", arguments: '{"port":4173}' }
  const [parsed] = decode([call], [lookup, other])
  if (parsed.name !== "lookup") assert.fail("wrong tool")
  const port: number = parsed.args
  assert.equal(port, 4173)
  for (const args of ['{"port":3,"nested":{"a":1,"\\u0061":2}}', '{"port":"text"}', "[]"])
    assert.throws(() => decode([call, { ...call, id: "two", arguments: args }], [lookup]))
  assert.throws(() => decode([call, call], [lookup]))
  assert.throws(() => decode([call], [other]))
})
