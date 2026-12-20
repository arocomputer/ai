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

/** A function the model may call. Build one with `tool` to get its arguments checked and typed. */
export type Tool<Name extends string = string, T = unknown> = {
  name: Name
  description: string
  /** JSON Schema for the arguments, or a Standard Schema that can describe itself as one. */
  schema: object
  /** Validates the arguments and throws when they're wrong. `decode` needs it. */
  parse?: (value: unknown) => T
}

export type Choice = "auto" | "required" | "none" | { name: string }

/** Token counts. `cached` is the part of `input` served from the provider's cache. */
export type Usage = { input: number; output: number; cached: number; cacheWrite?: number }

export type Outcome = "text" | "tools" | "refused" | "paused" | "truncated"

/** Limits in bytes for one serialized request and the decoded response bodies. */
export type Limits = { request: number; response: number; event: number; error: number }

/** Counts exclude HTTP headers. No credentials, prompts or response text are included. */
export type Stats = {
  /** Absent when the attempt fails before producing a valid response. */
  outcome?: Outcome
  requests: number
  sent: number
  received: number
  /** Milliseconds for the whole turn. */
  elapsed: number
  /** Milliseconds until the first text. */
  firstText?: number
  /** Reported output tokens per second including connection time. */
  speed?: number
  requestId?: string
}

export type RetryEvent = {
  /** Number of the failed attempt, starting at one. */
  attempt: number
  /** Milliseconds until the next attempt. */
  wait: number
  status: number
  code: string
}

/** What a protocol client sends. A connected client fills in the model and takes a `Turn`. */
export type Request = {
  model: string
  instructions: string
  messages: Message[]
  tools: Tool[]
  choice?: Choice
  effort?: string
  /** Request a JSON Schema or Standard Schema. Use parse() to validate the final answer locally. */
  schema?: object
  /** Require native schema support when supplying a schema. */
  strict?: boolean
  onRetry?: (event: RetryEvent) => void
  onStats?: (stats: Stats) => void
  /** Most tokens to generate, including thinking. ChatGPT plans set their own and reject this. */
  maxTokens?: number
  /** A stable id for the conversation, which gateways use to route and cache. */
  session?: string
  /** Receives text as it arrives. Only the completed response supplies tool calls. */
  onText?: (delta: string) => void
  signal?: AbortSignal
}

/** One turn for a connected client. Read live text with `stream`. */
export type Turn = Omit<Request, "instructions" | "model" | "tools" | "onText"> &
  Partial<Pick<Request, "instructions" | "tools">>

/** A validated turn. Only the outcomes `text` and `tools` are complete. */
export type Reply = {
  text: string
  /** Empty unless the outcome is `tools`. */
  calls: Call[]
  /** Append this to the conversation. It carries what the provider needs to continue. */
  message: Extract<Message, { role: "assistant" }>
  outcome: Outcome
  /** The provider's own reason for stopping. */
  stop?: string
  /** Absent when the provider didn't report it. */
  usage?: Usage
  model?: string
  requestId?: string
}

export function user(text: string): Message {
  return { role: "user", text }
}

/** Answer a tool call with its output, or with a description of why it failed. */
export function answer(call: Pick<Call, "id" | "name">, output: string): Message {
  return { role: "tool", id: call.id, name: call.name, output }
}

/** Generates one model turn. Implementations retry nothing; see `retry`. */
export type Provider = { generate(req: Request): Promise<Reply> }

/**
 * Provider or transport failure. Local failures use status 0. The message repeats only the
 * provider's error code, so it's safe to log. `detail` quotes the provider, and can echo the prompt.
 */
export class ProviderError extends Error {
  status: number
  code: string
  /** The provider's own explanation. Untrusted and private, so printing the error leaves it out. */
  detail?: string
  /** Milliseconds the provider asked to wait before retrying, from Retry-After. */
  wait?: number
  constructor(
    message: string,
    {
      status = 0,
      code = "",
      detail,
      wait,
    }: { status?: number; code?: string; detail?: string; wait?: number } = {},
  ) {
    super(message)
    this.name = "ProviderError"
    this.status = status
    this.code = code
    Object.defineProperty(this, "detail", { value: detail, writable: true, configurable: true, enumerable: false })
    this.wait = wait
  }
}

/** A finished reply that isn't the JSON answer requested. `reply` keeps it and its usage. */
export class AnswerError extends Error {
  reply: Reply
  constructor(message: string, reply: Reply, cause?: unknown) {
    super(message, { cause })
    this.name = "AnswerError"
    this.reply = reply
  }
}

/** Snapshot the requested policy before an asynchronous credential lookup or fetch. */
export function toolPolicy({ choice, tools }: Request) {
  if (choice === undefined) return
  const offered = new Set(tools.map((tool) => tool.name))
  const name = typeof choice === "object" && choice ? choice.name : undefined
  if (offered.size !== tools.length) throw new TypeError("Duplicate tool name")
  if (choice === "required" && !offered.size) throw new TypeError("Required tool choice needs tools")
  if (
    choice !== "required" &&
    choice !== "auto" &&
    choice !== "none" &&
    (typeof name !== "string" || !name.trim() || !offered.has(name))
  )
    throw new TypeError("Invalid tool choice or unknown tool")
  return (reply: Reply) => {
    const { calls, outcome } = reply
    if (outcome !== "text" && outcome !== "tools") return
    if (
      (choice === "required" && !calls.length) ||
      (choice === "none" && calls.length) ||
      (name !== undefined && (calls.length !== 1 || calls[0].name !== name)) ||
      calls.some((call) => !offered.has(call.name))
    )
      throw new ProviderError("provider ignored tool choice", { status: 200, code: "invalid_turn" })
  }
}

/** A key supplier receives true after the provider rejects its previous token. */
export type Key = string | ((renew: boolean) => Promise<string>)

export type Endpoint = {
  /** API root, such as `https://api.openai.com/v1`. */
  baseURL: string
  key: Key
  /** Your application's name and version, sent as the user agent. */
  app?: string
  /** Milliseconds to wait for a response to start, and for each later chunk. */
  timeout?: { firstByte?: number; idle?: number }
  limits?: Partial<Limits>
  /** Optional application transport for budgets or offline tests. */
  fetch?: (url: string, init: RequestInit) => Promise<globalThis.Response>
}
