// Shared turn types, HTTP transport, event framing and opt-in retry policy.
// Callers own conversation history and decide which tools to execute.

/** One entry of a conversation, independent of the protocol that produced it. */
export type Message =
  | { role: "user"; text: string }
  | { role: "assistant"; text: string; calls: Call[]; native?: Native }
  | { role: "tool"; id: string; name: string; output: string }

/** A tool call the model made; `arguments` is the JSON text it produced. */
export type Call = { id: string; name: string; arguments: string }

/**
 * The provider's own items for an assistant message, replayed verbatim only to the same
 * protocol: Responses' encrypted reasoning, Anthropic's signed thinking blocks.
 */
export type Native = { protocol: Protocol; items: unknown[] }

/** Wire formats understood by the built-in clients. */
export type Protocol = "responses" | "chat" | "anthropic"

/** A function the model may call, with a JSON Schema for its arguments. */
export type ToolSpec = { name: string; description: string; parameters: object }

/** Token counts. `cached` is the part of `input` served from the provider's cache. */
export type Usage = { input: number; output: number; cached: number }

/** One model turn to send. */
export type Request = {
  model: string
  instructions: string
  messages: Message[]
  tools: ToolSpec[]
  effort?: string
  /** A JSON Schema the final answer must match. */
  schema?: object
  /** Most output tokens; required by Anthropic, optional elsewhere. */
  maxOutput?: number
  /** A stable id for the conversation, which gateways use to route and cache. */
  session?: string
  /** Receives text as it arrives. Only the completed response supplies tool calls. */
  onText?: (delta: string) => void
  signal?: AbortSignal
}

/**
 * What one turn produced. `incomplete` names why the model stopped before finishing, such as
 * running out of output tokens.
 */
export type Response = { message: Extract<Message, { role: "assistant" }>; usage: Usage; incomplete?: string }

/** Completes one model turn. Implementations retry nothing; see `withRetries`. */
export type Provider = { complete(req: Request): Promise<Response> }

/** A failure the provider reported. `status` is 0 when no HTTP response arrived. */
export class ProviderError extends Error {
  status: number
  code: string
  /** Seconds the provider asked to wait before retrying, from Retry-After. */
  retryAfter?: number
  constructor(message: string, status = 0, code = "", retryAfter?: number) {
    super(message)
    this.status = status
    this.code = code
    this.retryAfter = retryAfter
  }
}

/**
 * A credential: a fixed key, or a function that returns a current token, asked to renew it
 * when the provider has refused the last one.
 */
export type Key = string | ((renew: boolean) => Promise<string>)

/** Where a protocol client sends its requests and with what credential. */
export type Endpoint = {
  baseURL: string
  key: Key
  userAgent?: string
  /** Optional application transport for budgets or offline tests. */
  fetch?: (url: string, init: RequestInit) => Promise<globalThis.Response>
}

/**
 * POSTs a request to `path` with the endpoint's credential, in the headers `auth` makes from it.
 * A renewable credential the provider refuses (401) is renewed and the request sent once more.
 */
export async function send(endpoint: Endpoint, path: string, auth: (key: string) => Record<string, string>, req: Request, body: object): Promise<globalThis.Response> {
  const headers = async (renew: boolean) => {
    const key = typeof endpoint.key === "string" ? endpoint.key : await endpoint.key(renew)
    return { ...(key ? auth(key) : {}), ...identity(req, endpoint.userAgent) }
  }
  const url = `${endpoint.baseURL.replace(/\/+$/, "")}${path}`
  const target = new URL(url)
  const local = ["localhost", "[::1]"].includes(target.hostname) || /^127\.\d+\.\d+\.\d+$/.test(target.hostname)
  if (target.username || target.password || target.search || target.hash ||
      (target.protocol !== "https:" && !(target.protocol === "http:" && (local || endpoint.key === ""))))
    throw new ProviderError("Use a trusted HTTPS endpoint or a local HTTP server without URL credentials")
  try {
    return await post(endpoint, url, await headers(false), body, req.signal)
  } catch (err) {
    if (typeof endpoint.key === "string" || !(err instanceof ProviderError) || err.status !== 401) throw err
    return post(endpoint, url, await headers(true), body, req.signal)
  }
}

/** The headers that identify the application and conversation to a provider. */
function identity(req: Request, userAgent = "arocomputer-ai"): Record<string, string> {
  return { "user-agent": userAgent, ...(req.session ? { "x-opencode-session": req.session } : {}) }
}

/** POSTs a JSON body and returns the streaming response, or throws the provider's error. */
async function post(endpoint: Endpoint, url: string, headers: Record<string, string>, body: object, signal?: AbortSignal): Promise<globalThis.Response> {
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

/** Reads `{"error": {"message", "code" | "type"}}` bodies, the shape all three protocols use. */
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
        } catch { throw new ProviderError("invalid event data", 200) }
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

/** How long retries may take in total, and how slow a failed attempt may be and still be retried. */
export type RetryPolicy = { budget: number; slow: number }

const defaultPolicy: RetryPolicy = { budget: 60_000, slow: 20_000 }

/**
 * Wraps a provider so transient failures (no response, 408, 429, 5xx, 529) are retried with
 * backoff, or after the wait the provider asked for. Retries stop once the total budget is
 * spent (a provider asking for longer than that isn't retried at all), and a failure that
 * itself took longer than `slow` is not retried, so one slow outage can't multiply into
 * minutes. `onRetry` hears each retry before its wait.
 */
export function withRetries(p: Provider, onRetry?: (attempt: number, err: ProviderError) => void, policy = defaultPolicy): Provider {
  return {
    async complete(req) {
      const start = Date.now()
      for (let attempt = 1; ; attempt++) {
        const began = Date.now()
        try {
          return await p.complete(req)
        } catch (err) {
          if (!(err instanceof ProviderError) || !transient(err) || req.signal?.aborted) throw err
          // The provider's own wait is kept whole: retrying sooner only fails again, so one
          // longer than the budget ends the retries here instead.
          const wait = err.retryAfter !== undefined ? err.retryAfter * 1000 : Math.min(2 ** (attempt - 1) * 1000, 30_000)
          if (Date.now() - began > policy.slow || Date.now() - start + wait > policy.budget) throw err
          onRetry?.(attempt, err)
          await sleep(wait, req.signal)
        }
      }
    },
  }
}

/**
 * Errors reported inside a stream arrive with status 200 and are transient only by their code.
 * A ChatGPT plan's usage errors pass only when they say usage couldn't be checked; a limit or
 * an ineligible account won't change by retrying.
 */
function transient(e: ProviderError): boolean {
  if (e.code.startsWith("subscription_sharing_")) return e.code.endsWith("_unavailable")
  if (e.status === 200) return /overloaded|server_error|rate_limit|timeout/i.test(e.code)
  return e.status === 0 || e.status === 408 || e.status === 429 || e.status >= 500
}

function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) return reject(signal.reason)
    const t = setTimeout(resolve, ms)
    signal?.addEventListener("abort", () => (clearTimeout(t), reject(signal.reason)), { once: true })
  })
}

/** True when an error says the conversation no longer fits the model's context window. */
export function overflowed(err: unknown): boolean {
  if (!(err instanceof ProviderError)) return false
  if (err.code === "context_length_exceeded") return true
  return err.status === 400 && /context (length|window)|too long|maximum context|too many tokens|exceeds? the (model|context)/i.test(err.message)
}
