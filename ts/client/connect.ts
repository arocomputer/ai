import { anthropic } from "../protocols/anthropic.ts"
import { chat } from "../protocols/chat.ts"
import { responses } from "../protocols/responses.ts"
import { destination, endpoints, goKey, needsKey, type ProviderName } from "../providers/endpoints.ts"
import { deadline, duration } from "../transport/deadline.ts"
import {
  AnswerError,
  type Endpoint,
  type Protocol,
  type Provider,
  type Reply,
  type Request,
  type Turn,
} from "../turn.ts"
import { parseUnique } from "./parse.ts"
import { probe, type ProbeOptions } from "./probe.ts"
import { retry } from "./retry.ts"
import { check, describe, standard, type JSONSchema, type Schema } from "../schema.ts"
import { stream } from "./stream.ts"

/** How to reach a provider. `key` is explicit, and a custom provider also needs a trusted `baseURL`. */
export type Options = {
  /** Use "" only for your own server without authentication. */
  key: Endpoint["key"]
  baseURL?: string
  protocol?: Protocol
  /** Names your application's tools on a ChatGPT plan. Responses only. */
  namespace?: string
  limits?: Endpoint["limits"]
  fetch?: Endpoint["fetch"]
  app?: string
  /** Extra attempts after a transient failure. Defaults to none. */
  retries?: number
  /** Milliseconds for the whole turn with its retries, or separate limits for each phase. */
  timeout?: number | { total?: number; firstByte?: number; idle?: number }
}

export type Client = ReturnType<typeof connect>

/**
 * Construct a stateless client for one model, such as `connect("openai/gpt-5", { key })`.
 * Everything after the first slash is the model ID. Pass the messages to include on every turn.
 */
export function connect(id: `${ProviderName}/${string}`, options: Options) {
  const slash = id.indexOf("/")
  const provider = id.slice(0, slash) as ProviderName
  const model = id.slice(slash + 1)
  // An unset variable in a template literal arrives as the text "undefined".
  if (slash < 1 || !model.trim() || model === "undefined")
    throw new Error(`Name a provider and model, such as "openai/gpt-5"`)
  const { namespace, app, retries = 0 } = options
  if (provider === "chatgpt" && !namespace?.trim())
    throw new Error("ChatGPT requires the public Responses endpoint and an application namespace")
  const { baseURL, protocol } = destination(provider, options.baseURL, options.protocol)
  if (namespace && protocol !== "responses") throw new TypeError("Only Responses accepts a namespace")
  if (typeof options.key !== "string" && typeof options.key !== "function")
    throw new TypeError(`Set key for ${provider}. Use "" only for a server without authentication`)
  const missing = `Set key for ${provider}. Its public endpoint rejects anonymous requests`
  let key = provider === "opencode-go" ? goKey(options.key) : options.key
  if (needsKey(provider, baseURL)) {
    if (typeof key === "function") {
      const supply = key
      key = async (renew) => {
        const supplied = await supply(renew)
        if (!supplied?.trim()) throw new Error(missing)
        return supplied
      }
    } else if (!key.trim()) throw new Error(missing)
  }
  const timeout = typeof options.timeout === "object" ? options.timeout : { total: options.timeout }
  const total = duration(timeout.total)
  if (!Number.isSafeInteger(retries) || retries < 0) throw new RangeError("Invalid retry count")
  if (provider === "opencode-go" && !app?.trim())
    throw new Error("OpenCode Go requires your application's name in app")
  const endpoint: Endpoint = {
    baseURL,
    key,
    app,
    fetch: options.fetch,
    limits: options.limits,
    timeout: { firstByte: duration(timeout.firstByte), idle: duration(timeout.idle) },
  }
  const client: Provider =
    protocol === "anthropic"
      ? anthropic(endpoint)
      : protocol === "chat"
        ? chat(endpoint)
        : responses(endpoint, {
            reasoning: baseURL === endpoints.openai,
            namespace,
            isolateNamedTool: provider === "llama.cpp",
          })
  const runner = retries ? retry(client, { attempts: retries + 1 }) : client
  async function run(input: Turn & Pick<Request, "onText">): Promise<Reply> {
    if (provider === "opencode-go" && !input.session?.trim())
      throw new Error("OpenCode Go requires a stable session ID per conversation")
    if (provider === "chatgpt" && input.maxTokens !== undefined)
      throw new TypeError("ChatGPT plans set their own output limit, so leave out maxTokens")
    const request = { ...input, instructions: input.instructions ?? "", tools: input.tools ?? [], model }
    if (!total) return runner.generate(request)
    const clock = deadline(input.signal)
    clock.start(total)
    try {
      return await runner.generate({ ...request, signal: clock.signal })
    } finally {
      clock.clear()
    }
  }

  type Question = Omit<Turn, "schema" | "tools" | "choice" | "strict"> & { mode?: "native" | "prompt" }
  /**
   * Ask for one JSON answer and validate it. Pass a Standard Schema, or a JSON Schema with a `parse`
   * that throws on invalid values. An AnswerError keeps the rejected reply.
   */
  async function parse<T>(input: Question & { schema: Schema<T> }): Promise<{ value: T; reply: Reply }>
  async function parse<T>(
    input: Question & { schema: JSONSchema; parse: (value: unknown) => T },
  ): Promise<{ value: Awaited<T>; reply: Reply }>
  async function parse(
    input: Question & { schema: object; parse?: (value: unknown) => unknown },
  ): Promise<{ value: unknown; reply: Reply }> {
    const { schema, parse, mode = "native", ...rest } = input
    const validate = standard(schema) ? (value: unknown) => check(schema, value) : parse
    if (!validate) throw new TypeError("A JSON Schema needs a parse function to validate the answer")
    // A turn shared with generate can still carry tools, which would replace the answer.
    const turn = { ...rest, tools: [], choice: undefined, strict: mode === "native" }
    const reply = await run(
      mode === "native"
        ? { ...turn, schema }
        : {
            ...turn,
            instructions:
              (rest.instructions ?? "") + "\nReturn only JSON matching " + JSON.stringify(describe(schema)),
          },
    )
    if (reply.outcome !== "text")
      throw new AnswerError("Expected a complete JSON answer, received " + reply.outcome, reply)
    let value: unknown
    try {
      value = parseUnique(reply.text)
    } catch {
      throw new AnswerError("Invalid JSON answer", reply)
    }
    try {
      return { value: await validate(value), reply }
    } catch (error) {
      throw new AnswerError(error instanceof Error ? error.message : "Rejected answer", reply, error)
    }
  }
  return {
    /** Wait for one validated turn. */
    generate: (input: Turn): Promise<Reply> => run(input),
    /** Send now and read text as it arrives. `reply` resolves to the validated turn. */
    stream: (input: Turn) => stream(run, input),
    probe: (options: ProbeOptions) => probe(run, options, provider === "chatgpt" ? undefined : 256),
    parse,
  }
}
