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

export type ToolChoice = "auto" | "required" | "none" | { name: string }

/** Token counts. `cached` is the part of `input` served from the provider's cache. */
export type Usage = { input: number; output: number; cached: number; cacheWrite?: number }

export type Outcome = "text" | "tools" | "refused" | "paused" | "truncated"

/** Limits in bytes for one serialized request and the decoded response bodies. */
export type Limits = { request: number; response: number; event: number; error: number }

/** Counts exclude HTTP headers. No credentials, prompts or response text are included. */
export type Diagnostics = {
  /** Absent when the attempt fails before producing a valid response. */
  outcome?: Outcome
  requests: number
  requestBytes: number
  responseBytes: number
  elapsedMs: number
  firstTextMs?: number
  /** Reported output tokens per second including connection time. */
  tokensPerSecond?: number
  requestId?: string
}

export type RetryEvent = {
  /** Number of the failed attempt, starting at one. */
  attempt: number
  delayMs: number
  status: number
  code: string
}

export type Request = {
  model: string
  instructions: string
  messages: Message[]
  tools: ToolSpec[]
  toolChoice?: ToolChoice
  effort?: string
  /** Request a schema. Use structured() to validate the final answer locally. */
  schema?: object
  /** Require native schema support when supplying a schema. */
  strictSchema?: boolean
  onRetry?: (event: RetryEvent) => void
  onDiagnostics?: (stats: Diagnostics) => void
  /** Requested output tokens, including thinking. Namespaced Responses omits this field. */
  maxOutput?: number
  /** A stable id for the conversation, which gateways use to route and cache. */
  session?: string
  /** Receives text as it arrives. Only the completed response supplies tool calls. */
  onText?: (delta: string) => void
  signal?: AbortSignal
}

export type Turn = Omit<Request, "instructions" | "model" | "tools"> &
  Partial<Pick<Request, "instructions" | "tools">>

/** An incomplete turn carries the provider's stop reason. */
export type Response = {
  message: Extract<Message, { role: "assistant" }>
  usage: Usage
  /** Built-in clients report these fields. Custom providers can opt in. */
  usageKnown?: boolean
  outcome?: Outcome
  stopReason?: string
  model?: string
  requestId?: string
  incomplete?: string
}

/** Completes one model turn. Implementations retry nothing; see `withRetries`. */
export type Provider = { complete(req: Request): Promise<Response> }

/**
 * Provider or transport failure. Local failures use status 0. The message never quotes the provider,
 * so it's safe to log. `detail` does, and can echo the prompt.
 */
export class ProviderError extends Error {
  status: number
  code: string
  /** The provider's own explanation. Treat it as untrusted and private. */
  detail?: string
  /** Seconds the provider asked to wait before retrying, from Retry-After. */
  retryAfter?: number
  constructor(message: string, status = 0, code = "", retryAfter?: number, detail?: string) {
    super(message)
    this.name = "ProviderError"
    this.status = status
    this.code = code
    this.retryAfter = retryAfter
    this.detail = detail
  }
}

/** A finished reply that isn't the JSON answer requested. `response` keeps the reply and its usage. */
export class AnswerError extends Error {
  response: Response
  constructor(message: string, response: Response, cause?: unknown) {
    super(message, { cause })
    this.name = "AnswerError"
    this.response = response
  }
}

/** Snapshot the requested policy before an asynchronous credential lookup or fetch. */
export function toolPolicy({ toolChoice, tools }: Request) {
  if (toolChoice === undefined) return
  const offered = new Set(tools.map((tool) => tool.name))
  const name = typeof toolChoice === "object" && toolChoice ? toolChoice.name : undefined
  if (offered.size !== tools.length) throw new TypeError("Duplicate tool name")
  if (toolChoice === "required" && !offered.size) throw new TypeError("Required tool choice needs tools")
  if (
    toolChoice !== "required" &&
    toolChoice !== "auto" &&
    toolChoice !== "none" &&
    (typeof name !== "string" || !name.trim() || !offered.has(name))
  )
    throw new TypeError("Invalid tool choice or unknown tool")
  return (reply: Response) => {
    if (reply.incomplete) return
    const calls = reply.message.calls
    if (
      (toolChoice === "required" && !calls.length) ||
      (toolChoice === "none" && calls.length) ||
      (name !== undefined && (calls.length !== 1 || calls[0].name !== name)) ||
      calls.some((call) => !offered.has(call.name))
    )
      throw new ProviderError("provider ignored tool choice", 200, "invalid_turn")
  }
}

/** A key supplier receives true after the provider rejects its previous token. */
export type Key = string | ((renew: boolean) => Promise<string>)

export type Endpoint = {
  baseURL: string
  key: Key
  userAgent?: string
  firstByteTimeout?: number
  idleTimeout?: number
  limits?: Partial<Limits>
  /** Optional application transport for budgets or offline tests. */
  fetch?: (url: string, init: RequestInit) => Promise<globalThis.Response>
}
