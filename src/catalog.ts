// Resolve models.dev metadata without making a network request or reading credentials.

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

type Prices = {
  input?: number
  output?: number
  cache_read?: number
  cache_write?: number
  tiers?: unknown
  context_over_200k?: unknown
  reasoning?: number
}

type ModelEntry = {
  id: string
  name: string
  tool_call?: boolean
  structured_output?: boolean
  reasoning?: boolean
  limit?: { context?: number; output?: number }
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
  output?: number
  cost?: Prices
  tools?: boolean
  structured?: boolean
  reasoning: boolean
}

/** Fallback URLs for models.dev entries that only specify the SDK. */
export const endpoints: Record<string, string> = {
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
        (model.provider !== undefined && (!record(model.provider) || !route(model.provider))) ||
        !numbers(model.limit, ["context", "output"], true) ||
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
  const m = p.models[mid]
  const npm = m.provider?.npm ?? p.npm ?? ""
  const baseURL = (m.provider?.api ?? p.api ?? (Object.hasOwn(endpoints, npm) ? endpoints[npm] : "")).replace(
    /\/+$/,
    "",
  )
  const protocol: Protocol =
    npm === "@ai-sdk/openai" ? "responses" : npm === "@ai-sdk/anthropic" ? "anthropic" : "chat"
  if (unsupportedSDK.test(npm) || !baseURL)
    throw new Error(`${name} needs ${npm || "an SDK"}, which is unsupported`)
  return {
    provider: pid,
    id: mid,
    name: m.name,
    protocol,
    baseURL,
    env: p.env ?? [],
    context: m.limit?.context,
    output: m.limit?.output,
    ...(m.cost ? { cost: m.cost } : {}),
    tools: m.tool_call,
    structured: m.structured_output,
    reasoning: m.reasoning ?? false,
  }
}

/** Explain unmet requirements without selecting another provider or route. */
export function unsupported(
  model: Model,
  needs: { tools?: boolean; structured?: boolean; context?: number; output?: number },
) {
  const reasons: string[] = []
  for (const key of ["tools", "structured"] as const)
    if (needs[key] && !model[key]) reasons.push(key + (model[key] === false ? " unsupported" : " unknown"))
  for (const key of ["context", "output"] as const) {
    const requested = needs[key]
    if (requested === undefined) continue
    if (!Number.isSafeInteger(requested) || requested < 1) throw new RangeError("invalid token requirement")
    const limit = model[key]
    if (!limit) reasons.push(key + " limit unknown")
    else if (limit < requested) reasons.push(key + " limit " + limit + " below " + requested)
  }
  return reasons
}

/** Estimate a flat USD text-token charge. Unreported counts or ambiguous rates have no estimate. */
export function estimateCost(model: Model, turn: Pick<Response, "usage" | "usageKnown">): number | undefined {
  const price = model.cost
  if (!turn.usageKnown || !price || price.tiers || price.context_over_200k || price.reasoning != null) return
  const { input, output, cached, cacheWrite = 0 } = turn.usage
  const amounts = [input - cached - cacheWrite, output, cached, cacheWrite]
  const rates = [price.input, price.output, price.cache_read, price.cache_write]
  let total = 0
  for (const [i, n] of amounts.entries()) {
    if (!Number.isSafeInteger(n) || n < 0) return
    if (n === 0) continue
    const rate = rates[i]
    if (rate == null || !Number.isFinite(rate) || rate < 0) return
    total += n * rate
  }
  return Number.isFinite(total) ? total / 1_000_000 : undefined
}
