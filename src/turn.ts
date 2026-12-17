// A turn carries the transcript and tools supplied by the caller.

export type Message =
  | { role: "user"; text: string }
  | { role: "assistant"; text: string; calls: Call[]; native?: Native }
  | { role: "tool"; id: string; name: string; output: string }

/** A tool call the model made; `arguments` is the JSON text it produced. */
export type Call = { id: string; name: string; arguments: string }

/** Replay signed or encrypted items only with their original protocol. */
export type Native = { protocol: Protocol; items: unknown[] }

export type Protocol = "responses" | "chat" | "anthropic"

/** A function the model may call, with a JSON Schema for its arguments. */
export type ToolSpec = { name: string; description: string; parameters: object }

/** Token counts. `cached` is the part of `input` served from the provider's cache. */
export type Usage = { input: number; output: number; cached: number }

export type Request = {
  model: string
  instructions: string
  messages: Message[]
  tools: ToolSpec[]
  effort?: string
  /** A JSON Schema the final answer must match. */
  schema?: object
  /** Requested output tokens. Anthropic thinking can raise the minimum. Namespaced Responses omits this field. */
  maxOutput?: number
  /** A stable id for the conversation, which gateways use to route and cache. */
  session?: string
  /** Receives text as it arrives. Only the completed response supplies tool calls. */
  onText?: (delta: string) => void
  signal?: AbortSignal
}

/** An incomplete turn carries the provider's stop reason. */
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

/** A key supplier receives true after the provider rejects its previous token. */
export type Key = string | ((renew: boolean) => Promise<string>)

export type Endpoint = {
  baseURL: string
  key: Key
  userAgent?: string
  /** Optional application transport for budgets or offline tests. */
  fetch?: (url: string, init: RequestInit) => Promise<globalThis.Response>
}
