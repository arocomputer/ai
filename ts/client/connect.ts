import { anthropic } from "../protocols/anthropic.ts"
import { chat } from "../protocols/chat.ts"
import { responsesProvider } from "../protocols/responses.ts"
import { goKey } from "../providers/opencode.ts"
import { destination, endpoints, needsKey, type ProviderName } from "../providers/endpoints.ts"
import { deadline, duration } from "../transport/deadline.ts"
import { AnswerError, type Endpoint, type Protocol, type Provider, type Response, type Turn } from "../turn.ts"
import { parseUnique } from "./parse.ts"
import { probe, type ProbeOptions } from "./probe.ts"
import { withRetries } from "./retry.ts"
import { streamTurn } from "./stream.ts"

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

/** Construct a stateless client. Pass the messages to include on every turn. */
export function connect(settings: Connection) {
  const { provider, model, apiKey, namespace } = settings
  if (!model.trim()) throw new Error("A model is required")
  if (provider === "chatgpt" && !namespace?.trim())
    throw new Error("ChatGPT requires the public Responses endpoint and an application namespace")
  const { baseURL, protocol } = destination(provider, settings.baseURL, settings.protocol)
  if (typeof apiKey !== "string" && typeof apiKey !== "function")
    throw new TypeError(`Set apiKey for ${provider}. Use "" only for a server without authentication`)
  const key = provider === "opencode-go" ? goKey(apiKey) : apiKey
  if (typeof key === "string" && !key.trim() && needsKey(provider, baseURL))
    throw new Error(`Set apiKey for ${provider}. Its public endpoint rejects anonymous requests`)
  const { retries = 0, userAgent } = settings
  const timeout = duration(settings.timeout)
  if (!Number.isSafeInteger(retries) || retries < 0) throw new RangeError("Invalid retry count")
  if (provider === "opencode-go" && !userAgent?.trim())
    throw new Error("OpenCode Go requires your application's userAgent")
  const endpoint = {
    baseURL,
    key,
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
        : responsesProvider(endpoint, {
            reasoning: baseURL === endpoints.openai,
            namespace,
            isolateNamedTool: provider === "llama.cpp",
          })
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
    probe: (options: ProbeOptions) => probe(complete, options),
    stream: (input: Omit<Turn, "onText">) => streamTurn(complete, input),
    /** Parse and validate one final JSON answer. The caller's parser must throw on invalid values. An AnswerError keeps the rejected reply. */
    async structured<T>(
      input: Omit<Turn, "schema" | "tools" | "toolChoice" | "strictSchema"> & {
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
        throw new AnswerError("Expected a complete JSON answer, received " + response.outcome, response)
      let value: unknown
      try {
        value = parseUnique(response.message.text)
      } catch {
        throw new AnswerError("Invalid JSON answer", response)
      }
      try {
        return { value: parse(value), response }
      } catch (error) {
        throw new AnswerError(error instanceof Error ? error.message : "Rejected answer", response, error)
      }
    },
  }
}
