import type { Key, Protocol } from "../turn.ts"

export const endpoints = {
  openai: "https://api.openai.com/v1",
  anthropic: "https://api.anthropic.com/v1",
  google: "https://generativelanguage.googleapis.com/v1beta/openai",
} as const

const defaults = {
  openai: [endpoints.openai, "responses"],
  chatgpt: [endpoints.openai, "responses"],
  anthropic: [endpoints.anthropic, "anthropic"],
  google: [endpoints.google, "chat"],
  openrouter: ["https://openrouter.ai/api/v1", "chat"],
  "opencode-go": ["https://opencode.ai/inference/go/openai/v1", "chat"],
  "llama.cpp": ["http://127.0.0.1:8080/v1", "chat"],
  ollama: ["http://127.0.0.1:11434/v1", "chat"],
  "ollama-cloud": ["https://ollama.com/v1", "chat"],
  azure: ["", "responses"],
  "amazon-bedrock": ["", "chat"],
  custom: ["", "chat"],
} as const

export type ProviderName = keyof typeof defaults

/** True for OpenAI's own API root, however it's spelled. */
export function isOpenAI(baseURL: string) {
  const url = URL.parse(baseURL)
  return !!url && url.origin + url.pathname.replace(/\/+$/, "") === endpoints.openai
}

/** True for a hosted service at its own address. A caller's own server may allow anonymous requests. */
export function needsKey(provider: ProviderName, baseURL: string) {
  // A wrong path still reaches the provider, so the host alone decides.
  if (provider === "openai" || provider === "anthropic")
    return URL.parse(baseURL)?.hostname.replace(/\.$/, "") === new URL(endpoints[provider]).hostname
  return provider !== "custom" && provider !== "llama.cpp" && provider !== "ollama"
}

/** Reject missing or malformed credentials before sending the user's prompt. */
export function goKey(key: Key): Key {
  function validate(value: string) {
    if (typeof value !== "string" || !value.trim()) throw new Error("Missing OpenCode Go key")
    if (/[^!-~]/.test(value)) throw new Error("Invalid OpenCode Go key")
    return value
  }
  return typeof key === "function" ? async (renew) => validate(await key(renew)) : validate(key)
}

export function destination(provider: ProviderName, url?: string, override?: Protocol) {
  if (!Object.hasOwn(defaults, provider))
    throw new Error(`Unknown provider "${provider}". Use ${Object.keys(defaults).join(", ")}`)
  const [root, protocol] = defaults[provider]
  if (provider === "opencode-go") {
    const baseURL = override === "anthropic" ? "https://opencode.ai/inference/go/anthropic/v1" : root
    if (url !== undefined && url.replace(/\/+$/, "") !== baseURL)
      throw new Error("OpenCode Go requires its public endpoint for this protocol")
    return { baseURL, protocol: override ?? protocol }
  }
  if (
    provider === "custom" ||
    provider === "llama.cpp" ||
    provider === "openai" ||
    provider === "anthropic"
  ) {
    if (!url && !root) throw new Error("A custom provider requires a baseURL")
    return { baseURL: (url ?? root).replace(/\/+$/, ""), protocol: override ?? protocol }
  }
  if (provider === "chatgpt" && ((url !== undefined && url !== root) || (override && override !== protocol)))
    throw new Error("ChatGPT requires the public Responses endpoint")
  const baseURL = (url ?? root).replace(/\/+$/, "")
  if (provider === "azure") {
    if (!/^https:\/\/[a-z0-9-]+\.openai\.azure\.com\/openai\/v1$/.test(baseURL))
      throw new Error("Use the Azure resource URL ending in .openai.azure.com/openai/v1")
  } else if (provider === "amazon-bedrock") {
    if (
      !/^https:\/\/(bedrock-runtime\.[a-z0-9-]+\.amazonaws\.com\/openai|bedrock-mantle\.[a-z0-9-]+\.api\.aws)\/v1$/.test(
        baseURL,
      )
    )
      throw new Error("Use a regional Bedrock Runtime or Mantle OpenAI endpoint")
  } else if (baseURL !== root) throw new Error("Use the public " + provider + " endpoint")
  if (override && override !== protocol) throw new Error("Unsupported protocol for " + provider)
  return { baseURL, protocol }
}
