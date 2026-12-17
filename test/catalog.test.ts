// Verify provider resolution against a minimal models.dev document.
import assert from "node:assert/strict"
import { test } from "node:test"
import { find, parseCatalog } from "../src/index.ts"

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
