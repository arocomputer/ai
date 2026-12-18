# Check models and costs

Use [models.dev](https://models.dev) to check whether a model supports
tool calls. After a request, [estimate its cost](#estimate-a-turn) from
the token counts. Your app decides when to download and cache the catalog.

## Check a model

Save this as `model.mts` in [your project](install.md) and set `MODEL` to
an OpenAI model ID. The example downloads the public catalog without
sending a prompt. It checks for tool support, an 8,192-token context
window and an output limit of at least 1,024 tokens.

```ts
import { find, parseCatalog, source, unsupported } from "@arocomputer/ai"

const response = await fetch(source, { signal: AbortSignal.timeout(10_000) })
if (!response.ok) throw new Error("Catalog unavailable")
const catalog = parseCatalog(await response.json())
const model = find(catalog, "openai/" + process.env.MODEL)
const reasons = unsupported(model, {
  tools: true,
  context: 8192,
  output: 1024,
})
console.log(model.id, reasons)
```

Run `bun model.mts` or `node model.mts`. You’ll see the model ID and a
list of reasons the model might fall short. An empty list means the
catalog reports support for every requested feature. A reason like
`tools unknown` means the catalog lacks evidence.

To check for [native structured answers](structured.md), add `structured: true`
to the criteria.
`find` takes a `provider/model` name and preserves further slashes in the
model ID. It throws for missing entries and unsupported routes.

For a repeatable check, use a reviewed snapshot like the
[offline catalog example](../test/consumer/catalog.ts). Treat endpoint URLs
and environment variable names as untrusted metadata. Choose trusted
destinations and keys in your app. The provider determines account access.

## Find matching models

To compare providers without a model request, run
[models.ts](../examples/models.ts) from the [source checkout](first.md#run-the-example).
For example, `bun examples/models.ts google` estimates the cost of 1,000
tool-enabled turns and lists the lowest priced matches.

In the current source build, load the public catalog explicitly or pass
a saved document to `parseCatalog`. The download has a 32 MiB limit and
a 30-second default timeout. Supply your own `signal` to change the deadline.

```ts
import { listModels, loadCatalog } from "@arocomputer/ai"

const catalog = await loadCatalog()
const choices = listModels(catalog, {
  provider: "google",
  tools: true,
  input: 6000,
  output: 1024,
})
console.log(choices.map(model => model.id))
```

`input` is your estimate, including conversation history and tools. Ai checks
any separate input limit, the output limit and room for both in the context
window. Even an output-only requirement must fit the context window.
Set `context` for a larger minimum window. You can also filter by
`protocol`, `structured` and `reasoning`. Results exclude unsupported routes
and models known to lack text output. Models requiring a resource-specific
URL may be absent. Availability and billing depend on your provider.
Selecting a model never sends a request.

## Estimate a turn

Pass the catalog entry for the model that actually served the request
and the completed response to `estimateCost`.

```ts
import { estimateCost, type Model, type Response } from "@arocomputer/ai"

export function price(model: Model, turn: Response) {
  const usd = estimateCost(model, turn)
  return usd === undefined ? "Price unknown" : "$" + usd.toFixed(6)
}
```

The estimate uses USD rates per million text tokens. For example,
1,000 uncached input tokens at $2 per million and 100 output tokens at
$10 per million add up to $0.003. Cache reads and writes are already part
of total input. Ai applies their separate rates where needed.

In the current source build, `costBreakdown(model, turn)` returns
`input`, `output`, `cacheRead`, `cacheWrite` and `total` in USD. For context
tiers, Ai uses the highest threshold strictly exceeded by total input
tokens, including cached tokens. The legacy 200k threshold applies only
when the catalog supplies no tiers.

A known free turn returns zero. Missing usage, missing applicable rates,
unsupported tiers and distinct reasoning prices return `undefined`.
Keep unknown prices visible. These estimates describe text tokens at
catalog prices. Check your provider for plan credits, discounts and fees.
