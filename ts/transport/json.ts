// Read small provider documents without following redirects or echoing private response bodies.
import { ProviderError, type Endpoint } from "../turn.ts"
import { waitFor, waitForResponse } from "./deadline.ts"

export type FetchOptions = { signal?: AbortSignal; fetch?: Endpoint["fetch"] }

export function isObject(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value)
}

export async function readJSON(
  url: string,
  options: FetchOptions,
  init: RequestInit = {},
  limit = 64 * 1024,
): Promise<unknown> {
  const signal = options.signal ?? AbortSignal.timeout(30_000)
  signal.throwIfAborted()
  const pending = (options.fetch ?? fetch)(url, { ...init, redirect: "error", signal })
  const res = await waitForResponse(pending, signal)
  if (!res.ok || !res.body) {
    void res.body?.cancel().catch(() => {})
    throw new ProviderError("Document request failed with HTTP " + res.status, { status: res.status })
  }
  return readDocument(res.body, res.status, limit, signal)
}

/** Limit the decoded stream even when a server omits Content-Length. */
export async function readDocument(
  body: ReadableStream<Uint8Array>,
  status: number,
  limit: number,
  signal: AbortSignal,
  onChunk?: () => void,
): Promise<unknown> {
  const reader = body.getReader()
  const decoder = new TextDecoder("utf-8", { fatal: true })
  let text = ""
  let size = 0
  try {
    while (true) {
      signal.throwIfAborted()
      const { done, value } = await waitFor(reader.read(), signal)
      if (done) break
      if (!value.byteLength) continue
      onChunk?.()
      size += value.byteLength
      if (size > limit) throw new ProviderError("Document byte limit exceeded", { code: "response_limit" })
      try {
        text += decoder.decode(value, { stream: true })
      } catch {
        throw new ProviderError("Invalid document JSON", { status, code: "invalid_json" })
      }
    }
    try {
      return JSON.parse(text + decoder.decode())
    } catch {
      throw new ProviderError("Invalid document JSON", { status, code: "invalid_json" })
    }
  } finally {
    void reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}

/** Reject duplicate object keys before a validator sees only the last value. */
export function parseUnique(json: string): unknown {
  const value: unknown = JSON.parse(json)
  const objects: Set<string>[] = []
  for (const [token] of json.matchAll(/[{}]|"(?:[^"\\]|\\.)*"(?:\s*:)?/g)) {
    if (token === "{") objects.push(new Set())
    else if (token === "}") objects.pop()
    else if (token.endsWith(":")) {
      const name = JSON.parse(token.slice(0, -1))
      const keys = objects.at(-1)!
      if (keys.has(name)) throw new Error("Duplicate JSON key")
      keys.add(name)
    }
  }
  return value
}
