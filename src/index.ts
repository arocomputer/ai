// Public entry point for application-owned model turns. No tools or credentials are discovered.
import { anthropic } from "./protocols/anthropic.ts"
import { chat } from "./protocols/chat.ts"
import { responses } from "./protocols/responses.ts"
import { endpoints } from "./catalog.ts"
import { deadline, duration } from "./deadline.ts"
import { destination, type ProviderName } from "./providers.ts"
import { streamTurn } from "./stream.ts"
import { withRetries } from "./retry.ts"
import type { Endpoint, Protocol, Provider, Request, Response } from "./turn.ts"

export { anthropic, chat, responses, type ProviderName }
export { tool, parseCalls, type Tool } from "./tools.ts"
export type { StreamEvent } from "./stream.ts"
export { beginOpenRouter, openCodeGoUsage, type GoMeter } from "./accounts.ts"
export {
  find,
  listModels,
  loadCatalog,
  parseCatalog,
  source,
  estimateCost,
  costBreakdown,
  unsupported,
  type Catalog,
  type Model,
  type Requirements,
} from "./catalog.ts"
export { ProviderError } from "./turn.ts"
export { overflowed, withRetries, type RetryPolicy } from "./retry.ts"
export type {
  Call,
  Diagnostics,
  Limits,
  Outcome,
  Endpoint,
  Key,
  Message,
  Native,
  Protocol,
  Provider,
  RetryEvent,
  Request,
  Response,
  ToolSpec,
  Usage,
} from "./turn.ts"

/** Bind a model and an explicit credential. Custom providers need a trusted base URL. */
export type Connection = {
  provider: ProviderName
  model: string
  apiKey: Endpoint["key"]
  baseURL?: string
  protocol?: Protocol
  namespace?: string
  limits?: Endpoint["limits"]
  fetch?: Endpoint["fetch"]
  userAgent?: string
  retries?: number
  timeout?: number
  firstByteTimeout?: number
  idleTimeout?: number
}

export type Turn = Omit<Request, "instructions" | "model" | "tools"> &
  Partial<Pick<Request, "instructions" | "tools">>

/** Construct a stateless client. Pass the messages to include on every turn. */
export function connect(settings: Connection) {
  const { provider, model, apiKey, namespace } = settings
  if (!model.trim()) throw new Error("A model is required")
  if (provider === "chatgpt" && !namespace?.trim())
    throw new Error("ChatGPT requires the public Responses endpoint and an application namespace")
  const { baseURL, protocol } = destination(provider, settings.baseURL, settings.protocol)
  const { retries = 0, userAgent } = settings
  const timeout = duration(settings.timeout)
  if (!Number.isSafeInteger(retries) || retries < 0) throw new RangeError("Invalid retry count")
  if (provider === "opencode-go" && !userAgent?.trim())
    throw new Error("OpenCode Go requires your application's userAgent")
  const endpoint = {
    baseURL,
    key: apiKey,
    fetch: settings.fetch,
    limits: settings.limits,
    userAgent,
    firstByteTimeout: duration(settings.firstByteTimeout),
    idleTimeout: duration(settings.idleTimeout),
  }
  const client: Provider =
    protocol === "anthropic"
      ? anthropic(endpoint)
      : protocol === "chat"
        ? chat(endpoint)
        : responses(endpoint, baseURL === endpoints["@ai-sdk/openai"], namespace)
  const runner = retries ? withRetries(client, undefined, { maxAttempts: retries + 1 }) : client
  async function complete(input: Turn): Promise<Response> {
    if (provider === "opencode-go" && !input.session?.trim())
      throw new Error("OpenCode Go requires a stable session ID per conversation")
    const request = { instructions: "", tools: [], ...input, model }
    if (!timeout) return runner.complete(request)
    const clock = deadline(input.signal)
    clock.start(timeout)
    try {
      return await runner.complete({ ...request, signal: clock.signal })
    } finally {
      clock.clear()
    }
  }

  return {
    complete,
    stream: (input: Omit<Turn, "onText">) => streamTurn(complete, input),
    /** Parse and validate one final JSON answer. The caller's parser must throw on invalid values. */
    async structured<T>(
      input: Omit<Turn, "schema" | "tools" | "strictSchema"> & {
        schema: object
        mode?: "native" | "prompt"
        parse: (value: unknown) => T
      },
    ) {
      const { schema, parse, mode = "native", ...rest } = input
      const response = await complete(
        mode === "native"
          ? { ...rest, tools: [], schema, strictSchema: true }
          : {
              ...rest,
              tools: [],
              instructions:
                (rest.instructions ?? "") + "\nReturn only JSON matching " + JSON.stringify(schema),
            },
      )
      if (response.outcome !== "text" || response.incomplete || response.message.calls.length)
        throw new Error("Expected a complete JSON answer, received " + response.outcome)
      let value: unknown
      try {
        value = JSON.parse(response.message.text)
      } catch {
        throw new Error("Invalid JSON answer")
      }
      return { value: parse(value), response }
    },
  }
}
