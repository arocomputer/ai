// Verify provider resolution against a minimal models.dev document.
import assert from "node:assert/strict"
import { test } from "node:test"
import { find, parseCatalog, estimateCost, unsupported } from "../src/index.ts"

test("nested model IDs can override both provider protocol and route", () => {
  const catalog = parseCatalog({ host: {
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
      () => parseCatalog({ p: { id: "p", name: "P", models: { m: { id: "m", name: "M", ...extra } } } }),
      /invalid catalog model/,
    )
  }
})

test("flat pricing separates cache reads and writes and never treats unknown usage as free", () => {
  const model = find(
    parseCatalog({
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
  const turn = { usageKnown: true, usage: { input: 12, output: 2, cached: 2, cacheWrite: 1 } }
  assert.equal(estimateCost(model, turn), 31 / 1_000_000)
  assert.equal(estimateCost(model, { ...turn, usageKnown: false }), undefined)
  assert.equal(estimateCost({ ...model, cost: { input: 2, output: 4 } }, turn), undefined)
  assert.equal(
    estimateCost({ ...model, cost: { input: 0, output: 0, cache_read: 0, cache_write: 0 } }, turn),
    0,
  )
  assert.deepEqual(unsupported(model, { tools: true, structured: true, context: 5000 }), [
    "tools unknown",
    "structured unsupported",
    "context limit 4096 below 5000",
  ])
})
