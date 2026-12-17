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
[offline catalog example](../examples/catalog.ts). Treat endpoint URLs
and environment variable names as untrusted metadata. Choose trusted
destinations and keys in your app. The provider determines account access.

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

The estimate uses flat USD rates per million text tokens. For example,
1,000 uncached input tokens at $2 per million and 100 output tokens at
$10 per million add up to $0.003. Cache reads and writes are already part
of total input. Ai applies their separate rates where needed.

A known free turn returns zero. Missing usage, missing applicable rates,
tiered pricing and separate reasoning prices return `undefined`. Keep
unknown prices visible and reconcile charges with the provider.
