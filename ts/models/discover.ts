import { deadline, duration, waitFor, waitForResponse } from "../transport/deadline.ts"
import { isObject, readDocument } from "../transport/json.ts"
import { trustedURL } from "../transport/url.ts"
import { ProviderError, type Endpoint } from "../turn.ts"
import type { TokenLimits } from "./budget.ts"

/** The server’s model ID and any advertised limits. */
export type DiscoveredModel = TokenLimits & {
  id: string
  /** The server's entry verbatim, including capabilities and limits Ai does not interpret. */
  reported: Record<string, unknown>
}

export type Discovery = {
  /** API root without trailing slashes. */
  baseURL: string
  /** Identifies a server observation independently of catalog metadata. */
  source: "server"
  models: DiscoveredModel[]
  /** Top-level response fields other than data, verbatim. */
  reported: Record<string, unknown>
}

export type DiscoverOptions = Endpoint & { signal?: AbortSignal }

const defaultBytes = 4 << 20
const defaultTimeout = 30_000

function invalid(status: number): ProviderError {
  return new ProviderError("Invalid model list", { status, code: "invalid_model_list" })
}

function readLimits(value: unknown, status: number): TokenLimits {
  if (value === undefined) return {}
  if (!isObject(value)) throw invalid(status)
  const limits: TokenLimits = {}
  for (const key of ["context", "input", "output"] as const) {
    const n = value[key]
    if (n === undefined) continue
    if (typeof n !== "number" || !Number.isSafeInteger(n) || n < 0) throw invalid(status)
    limits[key] = n
  }
  return limits
}

function readModels(value: unknown, status: number): Pick<Discovery, "models" | "reported"> {
  if (!isObject(value) || !Array.isArray(value.data)) throw invalid(status)
  const { data, ...reported } = value
  const ids = new Set<string>()
  const models: DiscoveredModel[] = []
  for (const entry of data) {
    if (!isObject(entry) || typeof entry.id !== "string" || !entry.id.trim() || ids.has(entry.id))
      throw invalid(status)
    ids.add(entry.id)
    const limits = readLimits(entry.limit, status)
    // llama.cpp reports the active window as n_ctx and the training window as n_ctx_train.
    if (limits.context === undefined && isObject(entry.meta) && entry.meta.n_ctx !== undefined) {
      const context = entry.meta.n_ctx
      if (typeof context !== "number" || !Number.isSafeInteger(context) || context < 0) throw invalid(status)
      limits.context = context
    }
    models.push({ id: entry.id, ...limits, reported: entry })
  }
  return { models, reported }
}

/** List models at an explicit API root. A key supplier can renew once on HTTP 401. */
export async function discover(options: DiscoverOptions): Promise<Discovery> {
  if (!isObject(options)) throw new TypeError("Discovery options are required")
  const { key, app, fetch: transport = fetch } = options
  if (typeof options.baseURL !== "string" || !options.baseURL.trim() || options.baseURL !== options.baseURL.trim())
    throw new TypeError("A baseURL is required without surrounding whitespace")
  if (typeof key !== "string" && typeof key !== "function")
    throw new TypeError("Use an explicit key or an empty string for anonymous access")
  if (typeof transport !== "function") throw new TypeError("fetch must be a function")
  const root = options.baseURL.replace(/\/+$/, "")
  const url = root + "/models"
  const target = trustedURL(url, key)
  const firstByte = duration(options.timeout?.firstByte)
  const idle = duration(options.timeout?.idle)
  if (options.limits !== undefined && !isObject(options.limits))
    throw new TypeError("byte limits must be an object")
  for (const n of Object.values(options.limits ?? {}))
    if (!Number.isSafeInteger(n) || n < 1) throw new RangeError("byte limits must be positive integers")
  const maxBytes = options.limits?.response ?? defaultBytes
  const parent = options.signal ?? AbortSignal.timeout(defaultTimeout)
  const clock = firstByte || idle ? deadline(parent) : undefined
  const signal = clock?.signal ?? parent
  signal.throwIfAborted()
  try {
    for (let attempt = 0; ; attempt++) {
      signal.throwIfAborted()
      const credential = typeof key === "string" ? key : await waitFor(key(attempt > 0), signal)
      signal.throwIfAborted()
      const headers: Record<string, string> = {
        accept: "application/json",
        "user-agent": app ?? "arocomputer-ai",
        ...(credential ? { authorization: "Bearer " + credential } : {}),
      }
      clock?.start(firstByte, "first_byte")
      let res: globalThis.Response
      try {
        res = await waitForResponse(
          transport(url, { method: "GET", headers, redirect: "error", signal }),
          signal,
        )
      } catch {
        signal.throwIfAborted()
        throw new ProviderError("cannot reach " + target.host)
      }
      if (!res.ok || !res.body) {
        void res.body?.cancel().catch(() => {})
        clock?.clear()
        if (res.status === 401 && !attempt && typeof key === "function") continue
        throw new ProviderError("Model discovery failed with HTTP " + res.status, { status: res.status })
      }
      const value = await readDocument(res.body, res.status, maxBytes, signal, () =>
        clock?.start(idle, "idle"),
      )
      signal.throwIfAborted()
      return { baseURL: root, source: "server", ...readModels(value, res.status) }
    }
  } finally {
    clock?.clear()
  }
}
