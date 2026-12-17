import { isObject } from "../transport/json.ts"
import type { Response } from "../turn.ts"
import type { Model, Prices, Rates } from "./catalog.ts"

function ratesFor(price: Prices, input: number): Rates | undefined {
  if (price.reasoning != null && price.reasoning !== price.output) return
  let rates: Rates = price
  let threshold = 0
  if (price.tiers !== undefined) {
    if (!Array.isArray(price.tiers) || !price.tiers.length) return
    const seen = new Set<number>()
    for (const tier of price.tiers) {
      if (!isObject(tier) || !isObject(tier.tier) || tier.tier.type !== "context") return
      const size = tier.tier.size
      if (typeof size !== "number" || !Number.isSafeInteger(size) || size < 1 || seen.has(size)) return
      seen.add(size)
      if (input > size && size > threshold) {
        threshold = size
        rates = tier
      }
    }
  } else if (input > 200_000 && price.context_over_200k !== undefined) {
    if (!isObject(price.context_over_200k)) return
    rates = price.context_over_200k
  }
  if (rates.reasoning != null && rates.reasoning !== rates.output) return
  return rates
}

/** Estimate the text-token components in USD. Unknown usage or rates have no estimate. */
export function costBreakdown(model: Model, turn: Pick<Response, "usage" | "usageKnown">) {
  if (!turn.usageKnown || !model.cost) return
  const { input, output, cached, cacheWrite = 0 } = turn.usage
  if (![input, output, cached, cacheWrite].every((n) => Number.isSafeInteger(n) && n >= 0)) return
  const price = ratesFor(model.cost, input)
  if (!price) return
  const amounts = [input - cached - cacheWrite, output, cached, cacheWrite]
  const rates = [price.input, price.output, price.cache_read, price.cache_write]
  const costs: number[] = []
  for (const [i, n] of amounts.entries()) {
    const rate = rates[i]
    if (n < 0 || (n && (rate == null || !Number.isFinite(rate) || rate < 0))) return
    costs.push(n ? n * rate! : 0)
  }
  const total = costs.reduce((sum, value) => sum + value, 0)
  if (!Number.isFinite(total)) return
  return {
    input: costs[0] / 1e6,
    output: costs[1] / 1e6,
    cacheRead: costs[2] / 1e6,
    cacheWrite: costs[3] / 1e6,
    total: total / 1e6,
  }
}

export function estimateCost(model: Model, turn: Pick<Response, "usage" | "usageKnown">): number | undefined {
  return costBreakdown(model, turn)?.total
}
