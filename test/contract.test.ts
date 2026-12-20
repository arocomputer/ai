// The portable fixtures describe one turn and its interrupted counterpart.
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { test } from "node:test"
import {
  connect,
  costBreakdown,
  discover,
  find,
  listModels,
  overflowed,
  parseCatalog,
  ProviderError,
  tokenBudget,
  unsupported,
  type Model,
  type Protocol,
  type Request,
  type Requirements,
  type TokenLimits,
  type TokenNeed,
  type Usage,
} from "../ts/index.ts"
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

type Sent = { url: string; headers: Record<string, string>; body: unknown }
type RequestCase = Partial<Sent> & { name: string; connection: object; turn: object; rejected?: boolean }
const terminal: Record<string, object[]> = {
  responses: [{ type: "response.completed", response: { status: "completed" } }],
  chat: [{ choices: [{ delta: { content: "ok" }, finish_reason: "stop" }] }],
  messages: [{ type: "message_delta", delta: { stop_reason: "end_turn" } }, { type: "message_stop" }],
}
const requests: RequestCase[] = JSON.parse(
  readFileSync(new URL("../fixtures/requests.json", import.meta.url), "utf8"),
)
for (const { name, connection, turn, rejected, ...expected } of requests) {
  test("request / " + name, async () => {
    let sent: Sent | undefined
    const attempt = async () => {
      const client = connect({
        ...(connection as Parameters<typeof connect>[0]),
        fetch: async (url, init) => {
          const headers: Record<string, string> = {}
          new Headers(init.headers).forEach((value, key) => (headers[key] = value))
          sent = { url, headers, body: JSON.parse(String(init.body)) }
          return stream(...terminal[url.slice(url.lastIndexOf("/") + 1).replace("completions", "chat")])
        },
      })
      await client.complete(turn as Parameters<typeof client.complete>[0])
    }
    if (rejected) {
      await assert.rejects(attempt())
      return assert.equal(sent, undefined)
    }
    // Only the request is compared. A forced tool choice rejects this text reply.
    await attempt().catch(() => {})
    assert.deepEqual(sent, expected)
  })
}

type ErrorCase = {
  name: string
  protocol?: Protocol
  status?: number
  headers?: Record<string, string>
  body?: string
  chunks?: string[]
  hex?: string
  expected: {
    status: number
    code: string
    message: string
    detail?: string
    retryAfter?: number
    retried: boolean
    overflowed: boolean
  }
}
const failures: ErrorCase[] = JSON.parse(
  readFileSync(new URL("../fixtures/errors.json", import.meta.url), "utf8"),
)
for (const fixture of failures) {
  test("error / " + fixture.name, async () => {
    const settings = {
      provider: "custom" as const,
      baseURL: "https://example.invalid/v1",
      model: "fixture",
      apiKey: "k",
      protocol: fixture.protocol,
      fetch: async () =>
        fixture.status
          ? new Response(fixture.body, { status: fixture.status, headers: fixture.headers })
          : new Response(fixture.hex ? Buffer.from(fixture.hex, "hex") : fixture.chunks!.join("")),
    }
    const input = { messages: [{ role: "user" as const, text: "Look it up" }] }
    const error = await connect(settings)
      .complete(input)
      .then(
        () => assert.fail("expected a failure"),
        (e: unknown) => e,
      )
    assert.ok(error instanceof ProviderError)
    const { retried, overflowed: overflow, ...shape } = fixture.expected
    assert.deepEqual(
      {
        status: error.status,
        code: error.code,
        message: error.message,
        ...(error.detail === undefined ? {} : { detail: error.detail }),
        ...(error.retryAfter === undefined ? {} : { retryAfter: error.retryAfter }),
      },
      shape,
    )
    assert.equal(overflowed(error), overflow)
    const stop = new AbortController()
    let waited = false
    await assert.rejects(
      connect({ ...settings, retries: 1 }).complete({
        ...input,
        signal: stop.signal,
        onRetry() {
          waited = true
          stop.abort()
        },
      }),
    )
    assert.equal(waited, retried)
  })
}

const answers: { name: string; text: string; accepted: boolean }[] = JSON.parse(
  readFileSync(new URL("../fixtures/answers.json", import.meta.url), "utf8"),
)
for (const { name, text, accepted } of answers) {
  test("answer / " + name, async () => {
    const client = connect({
      provider: "custom",
      baseURL: "https://example.invalid/v1",
      model: "fixture",
      apiKey: "",
      fetch: async () => stream({ choices: [{ delta: { content: text }, finish_reason: "stop" }] }),
    })
    let parsed = false
    const turn = client.structured({
      messages: [{ role: "user", text: "Answer" }],
      schema: {},
      parse: () => (parsed = true),
    })
    if (accepted) await turn
    else await assert.rejects(turn)
    assert.equal(parsed, accepted)
  })
}

type CatalogFixture = {
  catalog: unknown
  find: { name: string; model?: Model; rejected?: boolean }[]
  list: { filter: Parameters<typeof listModels>[1]; models: string[] }[]
  unsupported: { model: string; needs: Requirements; reasons: string[] }[]
  cost: { model: string; usage: Usage; usageKnown: boolean; cost: object | null }[]
  budget: { limits: TokenLimits | null; need: TokenNeed; budget?: object; rejected?: boolean }[]
  invalid: { name: string; catalog: unknown }[]
  discover: { name: string; body: string; discovery?: object; rejected?: boolean }[]
}
const models: CatalogFixture = JSON.parse(
  readFileSync(new URL("../fixtures/catalog.json", import.meta.url), "utf8"),
)
// JSON has no undefined, so results are compared after the same round trip.
const plain = (value: unknown) => JSON.parse(JSON.stringify(value ?? null))

test("catalog / find, list and explain unmet requirements", () => {
  const catalog = parseCatalog(structuredClone(models.catalog))
  for (const { name, model, rejected } of models.find) {
    if (rejected) assert.throws(() => find(catalog, name), name)
    else assert.deepEqual(plain(find(catalog, name)), model, name)
  }
  for (const { filter, models: expected } of models.list)
    assert.deepEqual(
      listModels(catalog, filter).map((m) => m.provider + "/" + m.id),
      expected,
      JSON.stringify(filter),
    )
  for (const { model, needs, reasons } of models.unsupported)
    assert.deepEqual(unsupported(find(catalog, model), needs), reasons, model)
  for (const { name, catalog: document } of models.invalid) assert.throws(() => parseCatalog(document), name)
})

test("catalog / cost and token budget", () => {
  const catalog = parseCatalog(structuredClone(models.catalog))
  for (const { model, usage, usageKnown, cost } of models.cost)
    assert.deepEqual(plain(costBreakdown(find(catalog, model), { usage, usageKnown })), cost, model)
  for (const { limits, need, budget, rejected } of models.budget) {
    if (rejected) assert.throws(() => tokenBudget(limits ?? undefined, need))
    else assert.deepEqual(plain(tokenBudget(limits ?? undefined, need)), budget)
  }
})

for (const { name, body, discovery, rejected } of models.discover) {
  test("discover / " + name, async () => {
    const list = discover({
      baseURL: "https://example.invalid/v1/",
      key: "",
      fetch: async () => new Response(body),
    })
    if (rejected) await assert.rejects(list, { code: "invalid_model_list" })
    else assert.deepEqual(plain(await list), discovery)
  })
}
