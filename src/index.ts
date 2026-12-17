// Public entry point for application-owned model turns. No tools or credentials are discovered.
import { anthropic } from "./protocols/anthropic.ts"
import { chat } from "./protocols/chat.ts"
import { responses } from "./protocols/responses.ts"
import { endpoints } from "./catalog.ts"
import type { Endpoint, Protocol, Provider, Request, Response } from "./turn.ts"

export { anthropic, chat, responses }
export { find, parseCatalog, source, type Catalog, type Model } from "./catalog.ts"
export { ProviderError } from "./turn.ts"
export { overflowed, withRetries, type RetryPolicy } from "./retry.ts"
export type {
  Call,
  Endpoint,
  Key,
  Message,
  Native,
  Protocol,
  Provider,
  Request,
  Response,
  ToolSpec,
  Usage,
} from "./turn.ts"

/** Bind a model and an explicit credential. Custom providers need a trusted base URL. */
export type Connection = {
  provider: "openai" | "anthropic" | "chatgpt" | "custom"
  model: string
  apiKey: Endpoint["key"]
  baseURL?: string
  protocol?: Protocol
  namespace?: string
  fetch?: Endpoint["fetch"]
}

const openai = endpoints["@ai-sdk/openai"]
const defaults = {
  openai: { baseURL: openai, protocol: "responses" },
  chatgpt: { baseURL: openai, protocol: "responses" },
  anthropic: { baseURL: endpoints["@ai-sdk/anthropic"], protocol: "anthropic" },
  custom: { baseURL: "", protocol: "chat" },
} as const

type Turn = Omit<Request, "instructions" | "model" | "tools"> &
  Partial<Pick<Request, "instructions" | "tools">>

/** Construct a stateless client. Pass the messages to include on every turn. */
export function connect(settings: Connection) {
  const { provider, model, apiKey, namespace } = settings
  if (!model.trim()) throw new Error("A model is required")
  const { baseURL = defaults[provider].baseURL, protocol = defaults[provider].protocol } = settings
  if (!baseURL) throw new Error("A custom provider requires a base URL")
  if (provider === "chatgpt" && (baseURL !== openai || protocol !== "responses" || !namespace))
    throw new Error("ChatGPT requires the public Responses endpoint and an application namespace")
  const endpoint = { baseURL, key: apiKey, fetch: settings.fetch }
  const client: Provider =
    protocol === "anthropic"
      ? anthropic(endpoint)
      : protocol === "chat"
        ? chat(endpoint)
        : responses(endpoint, baseURL === openai, namespace)
  return {
    complete(input: Turn): Promise<Response> {
      return client.complete({ instructions: "", tools: [], ...input, model })
    },
  }
}
