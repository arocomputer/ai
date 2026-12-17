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
    throw new ProviderError("Document request failed with HTTP " + res.status, res.status)
  }
  const reader = res.body.getReader()
  const decoder = new TextDecoder("utf-8", { fatal: true })
  let text = ""
  let size = 0
  try {
    while (true) {
      signal.throwIfAborted()
      const { done, value } = await waitFor(reader.read(), signal)
      if (done) break
      size += value.byteLength
      if (size > limit) throw new ProviderError("Document byte limit exceeded", 0, "response_limit")
      text += decoder.decode(value, { stream: true })
    }
    try {
      return JSON.parse(text + decoder.decode())
    } catch {
      throw new ProviderError("Invalid document JSON", res.status, "invalid_json")
    }
  } finally {
    void reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}
