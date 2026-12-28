// A single bounded HTTP exchange, including at most one renewal after a 401.
import { trustedURL } from "./url.ts"
import { deadline, duration, waitFor, waitForResponse } from "./deadline.ts"
import {
  ProviderError,
  toolPolicy,
  type Stats,
  type Endpoint,
  type Limits,
  type Request,
  type Reply,
} from "../turn.ts"

const defaults: Limits = { request: 8 << 20, response: 16 << 20, event: 2 << 20, error: 64 << 10 }
export type Stream = AsyncIterable<{ event: string; data: any; raw: string }>

function exceeded(kind: keyof Limits): never {
  throw new ProviderError("provider " + kind + " byte limit exceeded", { code: kind + "_limit" })
}

export function interrupted(): never {
  throw new ProviderError("the response stream ended before the response completed", {
    code: "stream_interrupted",
  })
}

/** Describe a provider failure without quoting its explanation. The code appears only when it looks like an identifier. */
export function failure(summary: string, status: number, code: unknown, detail: unknown, wait?: number) {
  const id = String(code ?? "")
  return new ProviderError(summary + (/^[\w.-]{1,64}$/.test(id) ? ` (${id})` : ""), {
    status,
    code: id,
    detail: detail ? String(detail) : undefined,
    wait,
  })
}

export async function send(
  endpoint: Endpoint,
  path: string,
  auth: (key: string) => Record<string, string>,
  req: Request,
  body: object,
  decode: (stream: Stream, onText: Request["onText"]) => Promise<Reply>,
): Promise<Reply> {
  req.signal?.throwIfAborted()
  const checkTools = toolPolicy(req)
  const firstByte = duration(endpoint.timeout?.firstByte)
  const idle = duration(endpoint.timeout?.idle)
  const clock = firstByte || idle ? deadline(req.signal) : undefined
  const signal = clock?.signal ?? req.signal
  if (req.maxTokens !== undefined && (!Number.isSafeInteger(req.maxTokens) || req.maxTokens < 1))
    throw new RangeError("maxTokens must be a positive integer")
  const limits = { ...defaults, ...endpoint.limits }
  for (const n of Object.values(limits))
    if (!Number.isSafeInteger(n) || n < 1) throw new RangeError("byte limits must be positive integers")
  const { url, host } = trustedURL(endpoint.baseURL, path, endpoint.key)
  const start = performance.now()
  const stats: Stats = { requests: 0, sent: 0, received: 0, elapsed: 0 }
  let outputTokens: number | undefined
  const onText = (delta: string) => {
    signal?.throwIfAborted()
    if (!delta) return
    stats.firstText ??= performance.now() - start
    req.onText?.(delta)
  }
  try {
    const payload = JSON.stringify(body)
    const size = Buffer.byteLength(payload)
    if (size > limits.request) exceeded("request")
    for (let attempt = 0; ; attempt++) {
      signal?.throwIfAborted()
      const key =
        typeof endpoint.key === "string" ? endpoint.key : await waitFor(endpoint.key(attempt > 0), signal)
      signal?.throwIfAborted()
      const headers = {
        "content-type": "application/json",
        accept: "text/event-stream",
        "user-agent": endpoint.app ?? "arocomputer-ai",
        ...(key ? auth(key) : {}),
        ...(req.session ? { "x-opencode-session": req.session } : {}),
      }
      let res: globalThis.Response
      clock?.start(firstByte, "first_byte")
      stats.requests++
      stats.sent += size
      try {
        const pending = (endpoint.fetch ?? fetch)(url, {
          method: "POST",
          redirect: "error",
          headers,
          body: payload,
          signal,
        })
        res = await waitForResponse(pending, signal)
      } catch (err) {
        signal?.throwIfAborted()
        const detail = err instanceof Error ? err.message : undefined
        throw failure("cannot reach " + host, 0, "", detail)
      }
      stats.requestId = res.headers.get("x-request-id") ?? res.headers.get("request-id") ?? undefined
      const chunks = read(res, limits, stats, signal, clock, idle)
      if (!res.ok) {
        const decoder = new TextDecoder()
        let text = ""
        try {
          for await (const chunk of chunks) text += decoder.decode(chunk, { stream: true })
        } catch (err) {
          // The status and Retry-After still count when the explanation is cut off.
          if (!(err instanceof ProviderError) || err.code !== "stream_interrupted") throw err
        }
        signal?.throwIfAborted()
        clock?.clear()
        if (res.status === 401 && !attempt && typeof endpoint.key === "function") continue
        throw decodeError(res.status, text + decoder.decode(), retryAfter(res.headers.get("retry-after")))
      }
      const reply = await decode(events(chunks, limits.event), onText)
      signal?.throwIfAborted()
      checkTools?.(reply)
      outputTokens = reply.usage?.output
      stats.outcome = reply.outcome
      if (stats.requestId) reply.requestId = stats.requestId
      return reply
    }
  } finally {
    clock?.clear()
    stats.elapsed = performance.now() - start
    if (outputTokens !== undefined && stats.elapsed > 0)
      stats.speed = (outputTokens * 1000) / stats.elapsed
    req.onStats?.(stats)
  }
}

/** Count decoded bytes and cancel the body on early completion, abort or overflow. */
async function* read(
  res: globalThis.Response,
  limits: Limits,
  stats: Stats,
  signal?: AbortSignal,
  clock?: ReturnType<typeof deadline>,
  idle?: number,
) {
  const reader = res.body?.getReader()
  if (!reader) {
    signal?.throwIfAborted()
    return
  }
  const cancel = () => {
    void reader.cancel().catch(() => {})
  }
  signal?.addEventListener("abort", cancel, { once: true })
  try {
    signal?.throwIfAborted()
    let received = 0
    while (true) {
      const { done, value } = await reader.read()
      signal?.throwIfAborted()
      if (done) return
      if (!value.byteLength) continue
      clock?.start(idle, "idle")
      received += value.byteLength
      stats.received += value.byteLength
      if (stats.received > limits.response) exceeded("response")
      if (!res.ok && received > limits.error) exceeded("error")
      yield value
    }
  } catch (err) {
    signal?.throwIfAborted()
    if (err instanceof ProviderError) throw err
    throw new ProviderError("the response stream was interrupted", { code: "stream_interrupted" })
  } finally {
    signal?.removeEventListener("abort", cancel)
    cancel()
    reader.releaseLock()
  }
}

/** Read Retry-After as milliseconds. */
function retryAfter(value: string | null): number | undefined {
  if (!value) return
  if (/^\d+$/.test(value)) return Math.min(Number(value) * 1000, Number.MAX_SAFE_INTEGER)
  if (!/^[a-z]+,? .*\d\d:\d\d:\d\d/i.test(value)) return
  const time = Date.parse(value)
  if (Number.isFinite(time)) return Math.max(0, time - Date.now())
}

function decodeError(status: number, text: string, wait?: number): ProviderError {
  let detail: unknown
  let code: unknown
  try {
    const v = JSON.parse(text)
    const e = typeof v.error === "object" && v.error ? v.error : v
    detail = [e.message, v.error, v.detail].find((value) => typeof value === "string" && value)
    code = e.code ?? e.type
  } catch {
    detail = text.trim().slice(0, 300)
  }
  return failure(`HTTP ${status}`, status, code, detail, wait)
}

/** WHATWG SSE dispatch requires a blank line. EOF never flushes a pending frame. */
async function* events(chunks: AsyncIterable<Uint8Array>, limit: number): Stream {
  const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true })
  let event = "",
    line = "",
    data: string[] = []
  let size = 0,
    cr = false,
    first = true
  function decode(bytes: Uint8Array, stream: boolean) {
    try {
      return decoder.decode(bytes, { stream })
    } catch {
      throw new ProviderError("invalid UTF-8 in event", { status: 200 })
    }
  }
  for await (const chunk of chunks) {
    let start = 0
    for (let i = 0; i < chunk.length; i++) {
      const byte = chunk[i]
      if (cr && byte === 10) {
        if (size && ++size > limit) exceeded("event")
        cr = false
        start = i + 1
        continue
      }
      cr = byte === 13
      if (!cr && byte !== 10) {
        let end = i + 1
        while (end < chunk.length && chunk[end] !== 10 && chunk[end] !== 13) end++
        size += end - i
        i = end - 1
        if (size > limit) exceeded("event")
        continue
      }
      if (++size > limit) exceeded("event")
      line += decode(chunk.subarray(start, i), false)
      start = i + 1
      if (first) {
        line = line.replace(/^\uFEFF/, "")
        first = false
      }
      if (line === "") {
        size = 0
        if (data.length) {
          const text = data.join("\n")
          if (text === "[DONE]") return
          let value
          try {
            value = JSON.parse(text)
          } catch {
            throw new ProviderError("invalid event data", { status: 200 })
          }
          if (!value || typeof value !== "object" || Array.isArray(value))
            throw new ProviderError("invalid event data", { status: 200 })
          yield { event, data: value, raw: text }
        }
        event = ""
        data = []
      } else if (line.startsWith("event:")) event = line.slice(6).trim()
      else if (line === "data") data.push("")
      else if (line.startsWith("data:")) data.push(line.slice(5).replace(/^ /, ""))
      line = ""
    }
    if (start < chunk.length) line += decode(chunk.subarray(start), true)
  }
  if (size || line || data.length) throw new ProviderError("truncated event data", { code: "stream_interrupted" })
}
