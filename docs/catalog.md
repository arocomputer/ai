# Models and costs

Before you offer a tool, check whether the selected model supports it.
Ai reads [models.dev](https://models.dev) metadata when you supply it.
Your app decides when to download a catalog, how long to cache it and
which models users can select.

## Check a model

Set `MODEL` to an OpenAI model ID. This example downloads the public
catalog and makes no inference request. It checks whether a model can
use tools with an 8,192-token context and 1,024 tokens of output.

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

An empty list means the catalog meets the requested criteria. A reason
like `tools unknown` means the catalog lacks evidence. Add `structured: true`
when your app needs [native structured answers](structured.md).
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
