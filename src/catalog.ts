// Resolve models.dev metadata without making a network request or reading credentials.

import type { Protocol } from "./stream.ts"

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

type ModelEntry = {
  id: string
  name: string
  tool_call?: boolean
  reasoning?: boolean
  limit?: { context?: number; output?: number }
  cost?: { input?: number; output?: number }
  provider?: { npm?: string; api?: string }
}

/** A resolved catalog model: where, how, and what it can do. */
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
  cost?: { input?: number; output?: number }
  tools?: boolean
  reasoning: boolean
}

/**
 * Endpoints for SDK packages the catalog names without an address. All but the first two serve
 * OpenAI-compatible chat completions there.
 */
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

/** SDKs whose providers don't speak any of the library's three protocols. */
const foreign = /^@ai-sdk\/(google|google-vertex|azure|amazon-bedrock|gateway)$/


// Check maps before indexing them. Unknown fields remain available to the caller.
function record(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value)
}

/** Validate a models.dev document from a caller-selected source. */
export function parseCatalog(value: unknown): Catalog {
  if (!record(value)) throw new Error("invalid model catalog")
  for (const [id, p] of Object.entries(value)) {
    if (!record(p) || p.id !== id || typeof p.name !== "string" || !record(p.models) ||
        (p.env !== undefined && (!Array.isArray(p.env) || p.env.some((key) => typeof key !== "string"))))
      throw new Error("invalid catalog provider")
    for (const model of Object.values(p.models)) {
      if (!record(model) || typeof model.name !== "string" || typeof model.id !== "string")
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
  const baseURL = (m.provider?.api ?? p.api ?? endpoints[npm] ?? "").replace(/\/+$/, "")
  const protocol: Protocol = npm === "@ai-sdk/openai" ? "responses" : npm === "@ai-sdk/anthropic" ? "anthropic" : "chat"
  if (foreign.test(npm) || !baseURL) throw new Error(`${name} needs ${npm || "an SDK"}, which is unsupported`)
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
    reasoning: m.reasoning ?? false,
  }
}
