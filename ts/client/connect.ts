import { anthropic } from "../protocols/anthropic.ts"
import { chat } from "../protocols/chat.ts"
import { responsesProvider } from "../protocols/responses.ts"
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

/** How to reach a provider. `key` is explicit, and a custom provider also needs a trusted `url`. */
export type Options = {
  /** Use "" only for your own server without authentication. */
  key: Endpoint["key"]
  url?: string
  protocol?: Protocol
  /** Names your application's tools on a ChatGPT plan. Responses only. */
  namespace?: string
  limits?: Endpoint["limits"]
  fetch?: Endpoint["fetch"]
  app?: string
  /** Extra attempts after a transient failure. Defaults to none. */
  retries?: number
  /** Milliseconds for the whole turn with its retries, or separate limits for each phase. */
  timeout?: number | { total?: number; first?: number; idle?: number }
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
  const { baseURL: url, protocol } = destination(provider, options.url, options.protocol)
  if (namespace && protocol !== "responses") throw new TypeError("Only Responses accepts a namespace")
  if (typeof options.key !== "string" && typeof options.key !== "function")
    throw new TypeError(`Set key for ${provider}. Use "" only for a server without authentication`)
  const key = provider === "opencode-go" ? goKey(options.key) : options.key
  if (typeof key === "string" && !key.trim() && needsKey(provider, url))
    throw new Error(`Set key for ${provider}. Its public endpoint rejects anonymous requests`)
  const timeout = typeof options.timeout === "object" ? options.timeout : { total: options.timeout }
  const total = duration(timeout.total)
  if (!Number.isSafeInteger(retries) || retries < 0) throw new RangeError("Invalid retry count")
  if (provider === "opencode-go" && !app?.trim())
    throw new Error("OpenCode Go requires your application's name in app")
  const endpoint: Endpoint = {
    url,
    key,
    app,
    fetch: options.fetch,
    limits: options.limits,
    timeout: { first: duration(timeout.first), idle: duration(timeout.idle) },
  }
  const client: Provider =
    protocol === "anthropic"
      ? anthropic(endpoint)
      : protocol === "chat"
        ? chat(endpoint)
        : responsesProvider(endpoint, {
            reasoning: url === endpoints.openai,
            namespace,
            isolateNamedTool: provider === "llama.cpp",
          })
  const runner = retries ? retry(client, { attempts: retries + 1 }) : client
  async function run(input: Turn & Pick<Request, "onText">): Promise<Reply> {
    if (provider === "opencode-go" && !input.session?.trim())
      throw new Error("OpenCode Go requires a stable session ID per conversation")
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
  ): Promise<{ value: T; reply: Reply }>
  async function parse(
    input: Question & { schema: object; parse?: (value: unknown) => unknown },
  ): Promise<{ value: unknown; reply: Reply }> {
    const { schema, parse, mode = "native", ...rest } = input
    const validate = standard(schema) ? (value: unknown) => check(schema, value) : parse
    if (!validate) throw new TypeError("A JSON Schema needs a parse function to validate the answer")
    const reply = await run(
      mode === "native"
        ? { ...rest, schema, strict: true }
        : {
            ...rest,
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
    probe: (options: ProbeOptions) => probe(run, options, namespace ? undefined : 256),
    parse,
  }
}
