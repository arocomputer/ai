// Resolve local models.dev snapshots or explicitly load the public catalog.

import { readJSON, type FetchOptions } from "./json.ts"
import type { Protocol, Response } from "./turn.ts"

export const source = "https://models.dev/api.json"

/** models.dev's api.json: providers by id, each with its models by id. */
export type Catalog = Record<string, Entry>

type Entry = {
  id: string
  name: string
  env?: string[]
  npm?: string
  api?: string
  models: Record<string, ModelEntry>
}

type Rates = {
  input?: number
  output?: number
  cache_read?: number
  cache_write?: number
  reasoning?: number
}

type Prices = Rates & {
  tiers?: unknown
  context_over_200k?: unknown
}

type ModelEntry = {
  id: string
  name: string
  modalities?: { output?: string[] }
  tool_call?: boolean
  structured_output?: boolean
  reasoning?: boolean
  limit?: { context?: number; input?: number; output?: number }
  cost?: Prices
  provider?: { npm?: string; api?: string }
}

export type Model = {
  provider: string
  id: string
  name: string
  protocol: Protocol
  baseURL: string
  /** Environment variables that may hold the provider's credential, in order. */
  env: string[]
  context?: number
  input?: number
  output?: number
  cost?: Prices
  tools?: boolean
  structured?: boolean
  reasoning: boolean
}

/** Fallback URLs for models.dev entries that only specify the SDK. */
export const endpoints: Record<string, string> = {
  "@ai-sdk/google": "https://generativelanguage.googleapis.com/v1beta/openai",
  "@ai-sdk/openai": "https://api.openai.com/v1",
  "@ai-sdk/anthropic": "https://api.anthropic.com/v1",
  "@ai-sdk/xai": "https://api.x.ai/v1",
  "@ai-sdk/mistral": "https://api.mistral.ai/v1",
  "@ai-sdk/groq": "https://api.groq.com/openai/v1",
  "@ai-sdk/togetherai": "https://api.together.xyz/v1",
  "@ai-sdk/cerebras": "https://api.cerebras.ai/v1",
  "@ai-sdk/deepinfra": "https://api.deepinfra.com/v1/openai",
  "@ai-sdk/perplexity": "https://api.perplexity.ai",
}

const unsupportedSDK = /^@ai-sdk\/(google|google-vertex|azure|amazon-bedrock|gateway)$/

function record(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value)
}

function route(value: Record<string, unknown>) {
  return [value.api, value.npm].every((v) => v === undefined || typeof v === "string")
}

function numbers(value: unknown, keys: string[], integer = false) {
  if (value === undefined) return true
  if (!record(value)) return false
  return keys.every((key) => {
    const n = value[key]
    return (
      n === undefined ||
      (typeof n === "number" && Number.isFinite(n) && n >= 0 && (!integer || Number.isSafeInteger(n)))
    )
  })
}

/** Fetch only the public catalog. Pass stored snapshots directly to parseCatalog instead. */
export async function loadCatalog(options: FetchOptions = {}): Promise<Catalog> {
  return parseCatalog(await readJSON(source, options, {}, 32 << 20))
}

/** Validate a models.dev document from a caller-selected source. */
export function parseCatalog(value: unknown): Catalog {
  if (!record(value)) throw new Error("invalid model catalog")
  for (const [id, p] of Object.entries(value)) {
    if (
      !record(p) ||
      p.id !== id ||
      !route(p) ||
      typeof p.name !== "string" ||
      !record(p.models) ||
      (p.env !== undefined && (!Array.isArray(p.env) || p.env.some((key) => typeof key !== "string")))
    )
      throw new Error("invalid catalog provider")
    for (const [key, model] of Object.entries(p.models)) {
      if (
        !record(model) ||
        typeof model.name !== "string" ||
        model.id !== key ||
        [model.tool_call, model.reasoning, model.structured_output].some(
          (v) => v !== undefined && typeof v !== "boolean",
        ) ||
        (model.modalities !== undefined &&
          (!record(model.modalities) ||
            (model.modalities.output !== undefined &&
              (!Array.isArray(model.modalities.output) ||
                model.modalities.output.some((v) => typeof v !== "string"))))) ||
        (model.provider !== undefined && (!record(model.provider) || !route(model.provider))) ||
        !numbers(model.limit, ["context", "input", "output"], true) ||
        !numbers(model.cost, ["input", "output", "cache_read", "cache_write", "reasoning"])
      )
        throw new Error("invalid catalog model")
    }
  }
  return value as Catalog
}

/** Resolve provider/model, including model-specific routes and nested model IDs. */
export function find(catalog: Catalog, name: string): Model {
  const slash = name.indexOf("/")
  const pid = name.slice(0, slash)
  const mid = name.slice(slash + 1)
  if (slash <= 0 || !mid) throw new Error("expected provider/model")
  const p = Object.hasOwn(catalog, pid) && catalog[pid]
  if (!p || !Object.hasOwn(p.models, mid)) throw new Error(`no model ${name} in the catalog`)
  const model = resolve(p, p.models[mid])
  if (!model) throw new Error(name + " needs an unsupported provider SDK or endpoint")
  return model
}

function resolve(p: Entry, m: ModelEntry): Model | undefined {
  const npm = m.provider?.npm ?? p.npm ?? ""
  const google = p.id === "google" && npm === "@ai-sdk/google" && !m.provider?.api && !p.api
  const fallback = Object.hasOwn(endpoints, npm) ? endpoints[npm] : ""
  const baseURL = (m.provider?.api ?? p.api ?? fallback).replace(/\/+$/, "")
  const protocol: Protocol =
    npm === "@ai-sdk/openai" ? "responses" : npm === "@ai-sdk/anthropic" ? "anthropic" : "chat"
  if ((!google && unsupportedSDK.test(npm)) || !baseURL) return
  return {
    provider: p.id,
    id: m.id,
    name: m.name,
    protocol,
    baseURL,
    env: p.env ?? [],
    context: m.limit?.context,
    input: m.limit?.input,
    output: m.limit?.output,
    ...(m.cost ? { cost: m.cost } : {}),
    tools: m.tool_call,
    structured: m.structured_output,
    reasoning: m.reasoning ?? false,
  }
}

export type Requirements = {
  tools?: boolean
  structured?: boolean
  reasoning?: boolean
  context?: number
  input?: number
  output?: number
}

/** Discover usable catalog routes. No credentials, model selection or network requests. */
export function listModels(
  catalog: Catalog,
  filter: Requirements & { provider?: string; protocol?: Protocol } = {},
): Model[] {
  const matches: Model[] = []
  for (const p of Object.values(catalog)) {
    if (filter.provider && p.id !== filter.provider) continue
    for (const entry of Object.values(p.models)) {
      if (entry.modalities?.output && !entry.modalities.output.includes("text")) continue
      const model = resolve(p, entry)
      if (!model || (filter.protocol && model.protocol !== filter.protocol)) continue
      if (!unsupported(model, filter).length) matches.push(model)
    }
  }
  return matches
}

/** Explain unmet requirements without selecting another provider or route. */
export function unsupported(model: Model, needs: Requirements) {
  const reasons: string[] = []
  for (const key of ["tools", "structured", "reasoning"] as const)
    if (needs[key] && !model[key]) reasons.push(key + (model[key] === false ? " unsupported" : " unknown"))
  for (const n of [needs.input, needs.context, needs.output])
    if (n !== undefined && (!Number.isSafeInteger(n) || n < 1))
      throw new RangeError("invalid token requirement")
  if (needs.input && model.input !== undefined && model.input < needs.input)
    reasons.push("input limit " + model.input + " below " + needs.input)
  const combined = needs.input === undefined ? 0 : needs.input + (needs.output ?? 0)
  if (!Number.isSafeInteger(combined)) throw new RangeError("invalid combined context")
  const context = Math.max(combined, needs.context ?? 0) || undefined
  for (const key of ["context", "output"] as const) {
    const requested = key === "context" ? context : needs.output
    if (requested === undefined) continue
    const limit = model[key]
    if (!limit) reasons.push(key + " limit unknown")
    else if (limit < requested) reasons.push(key + " limit " + limit + " below " + requested)
  }
  return reasons
}

function ratesFor(price: Prices, input: number): Rates | undefined {
  if (price.reasoning != null && price.reasoning !== price.output) return
  let rates: Rates = price
  let threshold = 0
  if (price.tiers !== undefined) {
    if (!Array.isArray(price.tiers) || !price.tiers.length) return
    const seen = new Set<number>()
    for (const tier of price.tiers) {
      if (!record(tier) || !record(tier.tier) || tier.tier.type !== "context") return
      const size = tier.tier.size
      if (typeof size !== "number" || !Number.isSafeInteger(size) || size < 1 || seen.has(size)) return
      seen.add(size)
      if (input > size && size > threshold) {
        threshold = size
        rates = tier
      }
    }
  } else if (input > 200_000 && price.context_over_200k !== undefined) {
    if (!record(price.context_over_200k)) return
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
