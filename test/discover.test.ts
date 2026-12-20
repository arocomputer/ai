import assert from "node:assert/strict"
import { test } from "node:test"
import { discover } from "../ts/models/index.ts"

const root = "https://example.invalid/inference/v1"

test("discovery uses the configured llama.cpp context and keeps server claims separate", async () => {
  const entries = [
    { id: "local", meta: { n_ctx: 8192, n_ctx_train: 262144 }, capabilities: ["tools"] },
    { id: "other", meta: { n_ctx_train: 16384 } },
    { id: "gateway", limit: { input: 7000, output: 0 } },
  ]
  const list = await discover({
    baseURL: "http://127.0.0.1:8080/v1/",
    key: "",
    fetch: async (url, init) => {
      assert.equal(url, "http://127.0.0.1:8080/v1/models")
      assert.equal(init.method, "GET")
      assert.equal(init.redirect, "error")
      assert.equal(new Headers(init.headers).has("authorization"), false)
      return Response.json({ data: entries, has_more: false })
    },
  })
  assert.equal(list.source, "server")
  assert.deepEqual(list.reported, { has_more: false })
  assert.deepEqual(list.models, [
    { id: "local", context: 8192, reported: entries[0] },
    { id: "other", reported: entries[1] },
    { id: "gateway", input: 7000, output: 0, reported: entries[2] },
  ])
})

test("discovery rejects ambiguous IDs, malformed limits and invalid document bytes", async () => {
  for (const data of [null, [{ id: " " }], [{ id: "x" }, { id: "x" }], [{ id: "x", limit: { input: -1 } }]]) {
    await assert.rejects(discover({ baseURL: root, key: "", fetch: async () => Response.json({ data }) }), {
      code: "invalid_model_list",
    })
  }
  await assert.rejects(discover({ baseURL: root, key: "", fetch: async () => new Response(Uint8Array.of(255)) }), {
    code: "invalid_json",
  })
})

test("unsafe destinations fail before a key is requested", async () => {
  for (const url of [
    "http://example.invalid",
    root + "?x=1",
    root + "#x",
    "https://me@example.invalid",
  ]) {
    await assert.rejects(
      discover({
        baseURL: url,
        key: async () => assert.fail("credential lookup"),
        fetch: async () => assert.fail("request"),
      }),
      TypeError,
    )
  }
})

test("only a 401 renews discovery credentials once, on the original endpoint", async () => {
  const seen: string[] = []
  await assert.rejects(
    discover({
      baseURL: root,
      key: async (renew) => (renew ? "renewed" : "first"),
      fetch: async (url, init) => {
        assert.equal(url, root + "/models")
        seen.push(new Headers(init.headers).get("authorization")!)
        return new Response("private", { status: 401 })
      },
    }),
    { status: 401 },
  )
  assert.deepEqual(seen, ["Bearer first", "Bearer renewed"])
})

test("discovery cancels oversized and stalled bodies", async () => {
  for (const stalled of [true, false]) {
    let cancelled = false
    const body = new ReadableStream({
      start(c) {
        c.enqueue(new TextEncoder().encode('{"data":'))
      },
      cancel() {
        cancelled = true
      },
    })
    await assert.rejects(
      discover({
        baseURL: root,
        key: "",
        limits: { response: stalled ? 64 : 4 },
        timeout: { idle: 40 },
        fetch: async () => new Response(body),
      }),
      { code: stalled ? "idle_timeout" : "response_limit" },
    )
    assert.equal(cancelled, true)
  }
})

test("an aborted discovery and a stalled first byte respect the caller’s deadline", async () => {
  const signal = AbortSignal.abort()
  await assert.rejects(discover({ baseURL: root, key: async () => assert.fail("credential lookup"), signal }), {
    name: "AbortError",
  })
  await assert.rejects(
    discover({ baseURL: root, key: "", timeout: { firstByte: 40 }, fetch: () => new Promise(() => {}) }),
    { code: "first_byte_timeout" },
  )
})
