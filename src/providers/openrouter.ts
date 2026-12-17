import { createHash, randomBytes } from "node:crypto"
import { isObject, readJSON, type FetchOptions } from "../transport/json.ts"

/** Start one OpenRouter PKCE exchange. Omit callbackURL for a pasted authorization code. */
export function beginOpenRouter(options: FetchOptions & { callbackURL?: string; label?: string } = {}) {
  const callback = options.callbackURL === undefined ? undefined : new URL(options.callbackURL)
  if (
    callback &&
    (callback.hash ||
      callback.search ||
      callback.username ||
      callback.password ||
      (callback.protocol !== "https:" &&
        !(callback.protocol === "http:" && callback.hostname === "localhost")))
  )
    throw new Error("Expected a plain HTTPS or localhost callback URL")
  const verifier = randomBytes(32).toString("base64url")
  const state = randomBytes(32).toString("base64url")
  const url = new URL("https://openrouter.ai/auth")
  url.searchParams.set("code_challenge", createHash("sha256").update(verifier).digest("base64url"))
  url.searchParams.set("code_challenge_method", "S256")
  if (callback) {
    url.searchParams.set("callback_url", callback.href)
    url.searchParams.set("state", state)
  }
  if (options.label) url.searchParams.set("key_label", options.label)
  let used = false
  return {
    url: url.href,
    async finish(input: string): Promise<string> {
      if (used) throw new Error("Sign-in attempt already used")
      let code = input.trim()
      if (callback) {
        const returned = URL.parse(code)
        if (!returned) throw new Error("Invalid OpenRouter callback")
        const params = returned.searchParams
        if (
          returned.origin !== callback.origin ||
          returned.pathname !== callback.pathname ||
          returned.username ||
          returned.password ||
          returned.hash ||
          params.has("error") ||
          params.getAll("state").length !== 1 ||
          params.get("state") !== state ||
          params.getAll("code").length !== 1
        )
          throw new Error("Invalid OpenRouter callback")
        code = params.get("code")!
      }
      if (!code || /\s/.test(code)) throw new Error("Expected an authorization code")
      used = true
      const data = await readJSON("https://openrouter.ai/api/v1/auth/keys", options, {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ code, code_verifier: verifier, code_challenge_method: "S256" }),
      })
      if (!isObject(data) || typeof data.key !== "string" || !data.key.trim())
        throw new Error("Missing OpenRouter key")
      return data.key
    },
  }
}
