// Verify provider resolution against a minimal models.dev document.
import assert from "node:assert/strict"
import { test } from "node:test"
import { find, list, load, parse, cost, unsupported } from "../ts/models/index.ts"

const entry = {
  id: "demo",
  name: "Demo",
  tool_call: true,
  reasoning: true,
  limit: { input: 7000, context: 8192, output: 4000 },
}
const snapshot = {
  google: {
    id: "google",
    name: "Google",
    npm: "@ai-sdk/google",
    models: {
      demo: entry,
      voice: { ...entry, id: "voice", modalities: { output: ["audio"] } },
      plain: { ...entry, id: "plain", tool_call: false },
    },
  },
}

test("nested model IDs can override both provider protocol and route", () => {
  const catalog = parse({ host: {
    id: "host", name: "Host", npm: "@ai-sdk/openai",
    models: { "owner/m": { id: "owner/m", name: "M", provider: { npm: "@ai-sdk/anthropic", api: "https://example.invalid/v1/" }, limit: { context: 4000 } } },
  } })
  const model = find(catalog, "host/owner/m")
  assert.equal(model.protocol, "anthropic")
  assert.equal(model.baseURL, "https://example.invalid/v1")
  assert.equal(model.context, 4000)
  assert.throws(() => find(catalog, "host/constructor"), /no model/)
})

test("malformed optional metadata is rejected before selection", () => {
  for (const extra of [
    { tool_call: "no" },
    { limit: { context: -3 } },
    { cost: { input: "low" } },
    { provider: { api: 1 } },
  ]) {
    assert.throws(
      () => parse({ p: { id: "p", name: "P", models: { m: { id: "m", name: "M", ...extra } } } }),
      /invalid catalog model/,
    )
  }
})

test("flat pricing separates cache reads and writes and never treats unknown usage as free", () => {
  const model = find(
    parse({
      p: {
        id: "p",
        name: "P",
        npm: "@ai-sdk/anthropic",
        models: {
          m: {
            id: "m",
            name: "M",
            structured_output: false,
            limit: { context: 4096 },
            cost: { input: 2, output: 4, cache_read: 1, cache_write: 3 },
          },
        },
      },
    }),
    "p/m",
  )
  const turn = { usage: { input: 12, output: 2, cached: 2, cacheWrite: 1 } }
  assert.equal(cost(model, turn)?.total, 31 / 1_000_000)
  assert.equal(cost(model, { usage: undefined })?.total, undefined)
  assert.equal(cost({ ...model, cost: { input: 2, output: 4 } }, turn)?.total, undefined)
  assert.equal(
    cost({ ...model, cost: { input: 0, output: 0, cache_read: 0, cache_write: 0 } }, turn)?.total,
    0,
  )
  assert.deepEqual(unsupported(model, { tools: true, structured: true, context: 5000 }), [
    "tools unknown",
    "structured unsupported",
    "context limit 4096 below 5000",
  ])
})

test("discovery filters text models by capabilities, input and combined context", async () => {
  const catalog = await load({
    fetch: async (url, init) => {
      assert.equal(url, "https://models.dev/api.json")
      assert.equal(init.redirect, "error")
      assert.equal(init.headers, undefined)
      return Response.json(snapshot)
    },
  })
  const [model, ...others] = list(catalog, {
    provider: "google",
    tools: true,
    reasoning: true,
    input: 6000,
    output: 2000,
  })
  assert.equal(model.id, "demo")
  assert.deepEqual(others, [])
  assert.deepEqual(unsupported(model, { input: 7000, output: 1193 }), ["context limit 8192 below 8193"])
  assert.deepEqual(unsupported(model, { input: 7001 }), ["input limit 7000 below 7001"])
  assert.equal(list(catalog, { structured: true }).length, 0)
})

test("cost tiers follow the input threshold, even when out of order, without guessing missing prices", () => {
  const model = find(parse(snapshot), "google/demo")
  model.cost = {
    input: 1,
    output: 2,
    cache_read: 0.5,
    tiers: [
      { tier: { type: "context", size: 20 }, input: 10, output: 12 },
      { tier: { type: "context", size: 10 }, input: 3, output: 4, cache_read: 1 },
    ],
  }
  const reply = (input: number, cached = 0) => ({ usage: { input, output: 2, cached } })
  assert.equal(cost(model, reply(10))?.total, 14e-6)
  assert.deepEqual(cost(model, reply(11, 2)), {
    input: 27e-6,
    output: 8e-6,
    cached: 2e-6,
    cacheWrite: 0,
    total: 37e-6,
  })
  assert.equal(cost(model, reply(21))?.total, 234e-6)
  assert.equal(cost(model, reply(21, 2))?.total, undefined)
  model.cost.tiers = [{ tier: { type: "unknown", size: 20 }, input: 1, output: 1 }]
  assert.equal(cost(model, reply(10))?.total, undefined)
})

test("an output budget cannot exceed a smaller total context window", () => {
  const model = find(parse(snapshot), "google/demo")
  assert.deepEqual(unsupported({ ...model, context: 2048 }, { output: 2049 }), [
    "context limit 2048 below 2049",
  ])
  assert.throws(() => unsupported(model, { input: Number.MAX_SAFE_INTEGER, output: 1 }), RangeError)
})

test("cached tokens count toward long-context pricing without being charged twice", () => {
  const model = find(parse(snapshot), "google/demo")
  const rates = { input: 1, output: 2, cache_read: 0.5, cache_write: 3 }
  model.cost = { ...rates, context_over_200k: { ...rates, input: 2 } }
  const turn = { usage: { input: 200001, output: 5, cached: 10, cacheWrite: 2 } }
  assert.equal(cost(model, turn)?.total, (199989 * 2 + 10 + 5 + 6) / 1e6)
  assert.equal(cost(model, { usage: undefined })?.total, undefined)
  assert.equal(cost(model, { ...turn, usage: { ...turn.usage, input: 11 } })?.total, undefined)
  model.cost = { ...rates, reasoning: 4 }
  assert.equal(cost(model, turn)?.total, undefined)
})
