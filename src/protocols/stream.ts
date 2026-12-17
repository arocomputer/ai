// HTTP and server-sent events shared by the streaming protocols.
import { ProviderError, type Endpoint, type Request } from "../turn.ts"

/** Retry a rejected renewable credential once, with a fresh token. */
export async function send(
  endpoint: Endpoint,
  path: string,
  auth: (key: string) => Record<string, string>,
  req: Request,
  body: object,
): Promise<globalThis.Response> {
  if (req.maxOutput !== undefined && (!Number.isSafeInteger(req.maxOutput) || req.maxOutput < 1))
    throw new RangeError("maxOutput must be a positive integer")
  const headers = async (renew: boolean) => {
    const key = typeof endpoint.key === "string" ? endpoint.key : await endpoint.key(renew)
    return { ...(key ? auth(key) : {}), ...identity(req, endpoint.userAgent) }
  }
  const url = `${endpoint.baseURL.replace(/\/+$/, "")}${path}`
  const target = new URL(url)
  const local =
    ["localhost", "[::1]"].includes(target.hostname) || /^127\.\d+\.\d+\.\d+$/.test(target.hostname)
  if (
    target.username ||
    target.password ||
    target.search ||
    target.hash ||
    (target.protocol !== "https:" && !(target.protocol === "http:" && (local || endpoint.key === "")))
  )
    throw new ProviderError("Use a trusted HTTPS endpoint or a local HTTP server without URL credentials")
  try {
    return await post(endpoint, url, await headers(false), body, req.signal)
  } catch (err) {
    if (typeof endpoint.key === "string" || !(err instanceof ProviderError) || err.status !== 401) throw err
    return post(endpoint, url, await headers(true), body, req.signal)
  }
}

function identity(req: Request, userAgent = "arocomputer-ai"): Record<string, string> {
  return { "user-agent": userAgent, ...(req.session ? { "x-opencode-session": req.session } : {}) }
}

async function post(
  endpoint: Endpoint,
  url: string,
  headers: Record<string, string>,
  body: object,
  signal?: AbortSignal,
): Promise<globalThis.Response> {
  let res: globalThis.Response
  try {
    res = await (endpoint.fetch ?? fetch)(url, {
      redirect: "error",
      method: "POST",
      headers: { "content-type": "application/json", accept: "text/event-stream", ...headers },
      body: JSON.stringify(body),
      signal,
    })
  } catch (err) {
    if (signal?.aborted) throw err
    throw new ProviderError(`cannot reach ${new URL(url).host}: ${(err as Error).message}`)
  }
  if (!res.ok) {
    const text = await res.text().catch(() => "")
    const retry = Number(res.headers.get("retry-after"))
    throw decodeError(res.status, text, Number.isFinite(retry) && retry > 0 ? retry : undefined)
  }
  return res
}

function decodeError(status: number, text: string, retryAfter?: number): ProviderError {
  let message = `HTTP ${status}`
  let code = ""
  try {
    const v = JSON.parse(text)
    const e = typeof v.error === "object" && v.error ? v.error : v
    if (typeof e.message === "string" && e.message) message = e.message
    else if (typeof v.error === "string") message = v.error
    else if (typeof v.detail === "string" && v.detail) message = v.detail
    code = String(e.code ?? e.type ?? "")
  } catch {
    if (text.trim()) message = `HTTP ${status}: ${text.trim().slice(0, 300)}`
  }
  return new ProviderError(message, status, code, retryAfter)
}

/** Yields each server-sent event's name and parsed JSON data. Ignore comments and the [DONE] sentinel. */
export async function* events(res: globalThis.Response): AsyncGenerator<{ event: string; data: any }> {
  if (!res.body) return
  const decoder = new TextDecoder("utf-8", { fatal: true })
  let buffer = ""
  let event = ""
  let data: string[] = []
  const flush = function* () {
    if (data.length) {
      const text = data.join("\n")
      if (text !== "[DONE]") {
        try {
          const value = JSON.parse(text)
          if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error()
          yield { event, data: value }
        } catch {
          throw new ProviderError("invalid event data", 200)
        }
      }
    }
    event = ""
    data = []
  }
  try {
    for await (const chunk of res.body as AsyncIterable<Uint8Array>) {
      buffer += decoder.decode(chunk, { stream: true })
      let nl: number
      while ((nl = buffer.indexOf("\n")) >= 0) {
        const line = buffer.slice(0, nl).replace(/\r$/, "")
        buffer = buffer.slice(nl + 1)
        if (line === "") yield* flush()
        else if (line.startsWith("event:")) event = line.slice(6).trim()
        else if (line.startsWith("data:")) data.push(line.slice(5).trimStart())
      }
    }
  } catch (err) {
    if (err instanceof ProviderError || (err as Error).name === "AbortError") throw err
    throw new ProviderError(`the response stream was interrupted: ${(err as Error).message}`)
  }
  if (buffer.trim() || decoder.decode()) throw new ProviderError("truncated event data")
  yield* flush()
}
