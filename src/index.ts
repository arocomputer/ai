// Public entry point for application-owned model turns. No tools or credentials are discovered.
import { anthropic } from "./anthropic.ts"
import { chat } from "./chat.ts"
import { responses } from "./responses.ts"
import { endpoints } from "./catalog.ts"
import type { Endpoint, Protocol, Provider, Request, Response } from "./stream.ts"

export { anthropic, chat, responses }
export { find, parseCatalog, source, type Catalog, type Model } from "./catalog.ts"
export { ProviderError, overflowed, withRetries } from "./stream.ts"
export type { Call, Endpoint, Key, Message, Native, Protocol, Provider, Request, Response, RetryPolicy, ToolSpec, Usage } from "./stream.ts"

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

/** Construct a stateless client. Pass the messages to include on every turn. */
export function connect(settings: Connection) {
  const { provider, model, apiKey, namespace } = settings
  if (!model.trim()) throw new Error("A model is required")
  const openai = endpoints["@ai-sdk/openai"]
  const baseURL = settings.baseURL ?? (provider === "custom" ? "" : provider === "anthropic" ? endpoints["@ai-sdk/anthropic"] : openai)
  if (!baseURL) throw new Error("A custom provider requires a base URL")
  const protocol = settings.protocol ?? (provider === "anthropic" ? "anthropic" : provider === "custom" ? "chat" : "responses")
  if (provider === "chatgpt" && (baseURL !== openai || protocol !== "responses" || !namespace))
    throw new Error("ChatGPT requires the public Responses endpoint and an application namespace")
  const endpoint = { baseURL, key: apiKey, fetch: settings.fetch }
  const client: Provider = protocol === "anthropic" ? anthropic(endpoint)
    : protocol === "chat" ? chat(endpoint)
    : responses(endpoint, baseURL === openai, namespace)
  return {
    complete(input: Omit<Request, "instructions" | "model" | "tools"> & Partial<Pick<Request, "instructions" | "tools">>): Promise<Response> {
      return client.complete({ instructions: "", tools: [], ...input, model })
    },
  }
}
