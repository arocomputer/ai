import assert from "node:assert/strict"
import { test } from "node:test"
import {
  tool,
  parseCalls,
  find,
  listModels,
  loadCatalog,
  costBreakdown,
  estimateCost,
  parseCatalog,
  unsupported,
} from "../src/index.ts"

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

test("discovery filters text models by capabilities, input and combined context", async () => {
  const catalog = await loadCatalog({
    fetch: async (url, init) => {
      assert.equal(url, "https://models.dev/api.json")
      assert.equal(init.redirect, "error")
      assert.equal(init.headers, undefined)
      return Response.json(snapshot)
    },
  })
  const [model, ...others] = listModels(catalog, {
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
  assert.equal(listModels(catalog, { structured: true }).length, 0)
})

test("cost tiers follow the input threshold, even when out of order, without guessing missing prices", () => {
  const model = find(parseCatalog(snapshot), "google/demo")
  model.cost = {
    input: 1,
    output: 2,
    cache_read: 0.5,
    tiers: [
      { tier: { type: "context", size: 20 }, input: 10, output: 12 },
      { tier: { type: "context", size: 10 }, input: 3, output: 4, cache_read: 1 },
    ],
  }
  const reply = (input: number, cached = 0) => ({ usageKnown: true, usage: { input, output: 2, cached } })
  assert.equal(estimateCost(model, reply(10)), 14e-6)
  assert.deepEqual(costBreakdown(model, reply(11, 2)), {
    input: 27e-6,
    output: 8e-6,
    cacheRead: 2e-6,
    cacheWrite: 0,
    total: 37e-6,
  })
  assert.equal(estimateCost(model, reply(21)), 234e-6)
  assert.equal(estimateCost(model, reply(21, 2)), undefined)
  model.cost.tiers = [{ tier: { type: "unknown", size: 20 }, input: 1, output: 1 }]
  assert.equal(estimateCost(model, reply(10)), undefined)
})

test("typed tools reject ambiguous arguments, unknown tools and invalid values before returning a batch", () => {
  const lookup = tool({
    name: "lookup",
    description: "Look up the port",
    parameters: { type: "object" },
    parse(v) {
      if (!v || typeof v !== "object" || !("port" in v) || typeof v.port !== "number")
        throw new Error("Expected port")
      return v.port
    },
  })
  const other = tool({ name: "stop", description: "Stop", parameters: {}, parse: () => true })
  const call = { id: "one", name: "lookup", arguments: '{"port":4173}' }
  const [parsed] = parseCalls([call], [lookup, other])
  if (parsed.name !== "lookup") assert.fail("wrong tool")
  const port: number = parsed.args
  assert.equal(port, 4173)
  for (const args of ['{"port":3,"nested":{"a":1,"\\u0061":2}}', '{"port":"text"}', "[]"])
    assert.throws(() => parseCalls([call, { ...call, id: "two", arguments: args }], [lookup]))
  assert.throws(() => parseCalls([call, call], [lookup]))
  assert.throws(() => parseCalls([call], [other]))
})

test("an output budget cannot exceed a smaller total context window", () => {
  const model = find(parseCatalog(snapshot), "google/demo")
  assert.deepEqual(unsupported({ ...model, context: 2048 }, { output: 2049 }), [
    "context limit 2048 below 2049",
  ])
  assert.throws(() => unsupported(model, { input: Number.MAX_SAFE_INTEGER, output: 1 }), RangeError)
})

test("cached tokens count toward long-context pricing without being charged twice", () => {
  const model = find(parseCatalog(snapshot), "google/demo")
  const rates = { input: 1, output: 2, cache_read: 0.5, cache_write: 3 }
  model.cost = { ...rates, context_over_200k: { ...rates, input: 2 } }
  const turn = { usageKnown: true, usage: { input: 200001, output: 5, cached: 10, cacheWrite: 2 } }
  assert.equal(estimateCost(model, turn), (199989 * 2 + 10 + 5 + 6) / 1e6)
  assert.equal(estimateCost(model, { ...turn, usageKnown: false }), undefined)
  assert.equal(estimateCost(model, { ...turn, usage: { ...turn.usage, input: 11 } }), undefined)
  model.cost = { ...rates, reasoning: 4 }
  assert.equal(estimateCost(model, turn), undefined)
})
