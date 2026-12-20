// ChatGPT plan authorization for local applications. The caller owns account storage,
// refresh serialization and the per-installation host ID. No files are read here.
import { createHash, createPublicKey, randomBytes, verify } from "node:crypto"
import { createServer, type Server } from "node:http"
import type { AddressInfo } from "node:net"
import { isObject } from "../transport/json.ts"
import type { Endpoint } from "../turn.ts"

/** Send requests through your own transport, for example to control proxies or test offline. */
export type Transport = { fetch?: Endpoint["fetch"] }

const issuer = "https://auth.openai.com"
const scopes = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"
const planScope = "chatgpt.tokens.use.direct"
export const usagePage = "https://chatgpt.com/settings/usage"

/** Persist the registration separately from the lifetime of its access tokens. */
export type Account = {
  client_id: string
  subject: string
  email?: string
  id_token?: string
  access_token?: string
  refresh_token?: string
  /** Milliseconds since the epoch. */
  expires_at?: number
  scopes?: string[]
}

const b64 = (b: Buffer) => b.toString("base64url")

export type Attempt = {
  url: string
  port: number
  /** Resolves when the browser comes back to the 127.0.0.1 callback. */
  callback: Promise<string>
  /** Finishes with the address the browser landed on, from the callback or pasted. */
  finish(address: string): Promise<Account>
  /** Stops listening. Until then the listener keeps the process alive. */
  close(): void
}

/** A pasted callback can be corrected without replacing the active OAuth attempt. */
export class CallbackError extends Error {}

/**
 * A refusal from OpenAI. The message repeats only `code`, such as `invalid_grant`, so it's safe to
 * log. `detail` is OpenAI's own explanation, which printing the error leaves out. `status` is 0 for a sign-in refused in the browser.
 */
export class SignInError extends Error {
  status: number
  code: string
  detail?: string
  constructor(summary: string, status: number, code: unknown, detail: unknown) {
    const id = typeof code === "string" ? code : ""
    super(summary + (/^[\w.-]{1,64}$/.test(id) ? ` (${id})` : ""))
    this.name = "SignInError"
    this.status = status
    this.code = id
    const value = typeof detail === "string" ? detail : undefined
    Object.defineProperty(this, "detail", { value, writable: true, configurable: true, enumerable: false })
  }
}

/** Starts a sign-in: listens on a loopback port and builds the authorization address. */
export async function begin(
  options: Transport & { app: string; hostId: string; previous?: Account },
): Promise<Attempt> {
  const { app, hostId, previous } = options
  if (!app.trim() || !hostId.trim()) throw new Error("An application name and stable host ID are required")
  const state = b64(randomBytes(24))
  const nonce = b64(randomBytes(24))
  const verifier = b64(randomBytes(48))
  let landed: (address: string) => void = () => {}
  const callback = new Promise<string>((ok) => (landed = ok))
  const server = await listen((path) => {
    const q = parse(path)
    if (q.get("state") !== state || (!q.get("code") && !q.get("error"))) return false
    landed(`http://127.0.0.1${path}`)
    return true
  })
  const port = (server.address() as AddressInfo).port
  const redirect = `http://127.0.0.1:${port}/auth/callback`
  let used = false
  const params = new URLSearchParams({
    client_id: previous?.client_id ?? "dynamic_agent_client",
    ...(previous ? {} : { agent_name_hint: app }),
    ext_agent_host_id: hostId,
    ...(previous?.id_token ? { id_token_hint: previous.id_token } : {}),
    ...(previous?.email ? { login_hint: previous.email } : {}),
    response_type: "code",
    redirect_uri: redirect,
    scope: scopes,
    resource: "https://api.openai.com/v1",
    state,
    nonce,
    code_challenge_method: "S256",
    code_challenge: b64(createHash("sha256").update(verifier).digest()),
  })
  return {
    url: `${issuer}/api/accounts/authorize?${params}`,
    port,
    callback,
    close: () => server.close(),
    async finish(address) {
      if (used) throw new CallbackError("This attempt has already completed")
      const q = parse(address)
      if (!q.get("state") && /^(https:\/\/)?[\w.-]*(openai|chatgpt)\.com\//i.test(address.trim()))
        throw new CallbackError(
          `that is OpenAI's own page, where the sign-in isn't finished yet; approve there first. The address to paste starts with ${redirect}`,
        )
      if (!q.get("state"))
        throw new CallbackError(
          "that address has no sign-in state; copy the full callback URL from the browser's address bar",
        )
      if (q.get("state") !== state)
        throw new CallbackError(
          "that callback does not match this login; this login is still active, so use its link above and paste the complete callback URL",
        )
      if (q.get("error") === "access_denied")
        throw new Error("the sign-in was declined, so this app can't use your ChatGPT plan")
      if (q.get("error"))
        throw new SignInError("the sign-in failed", 0, q.get("error"), q.get("error_description"))
      const code = q.get("code")
      if (!code)
        throw new CallbackError(
          "that address has no sign-in code; paste the whole address the browser landed on",
        )
      const client = previous?.client_id ?? q.get("client_id")
      if (!client || client === "dynamic_agent_client")
        throw new Error("OpenAI didn't register this app; try signing in again")
      if (previous && q.get("client_id") && q.get("client_id") !== previous.client_id)
        throw new Error("the sign-in came back for a different registration; try again")
      used = true
      const tokens = await token(options, {
        grant_type: "authorization_code",
        client_id: client,
        code,
        code_verifier: verifier,
        redirect_uri: redirect,
        resource: "https://api.openai.com/v1",
      })
      const claims = await checkIdToken(options, tokens.id_token, client, nonce)
      if (previous && previous.subject !== claims.sub)
        throw new Error("that is a different ChatGPT account; sign out first to switch accounts")
      const a: Account = {
        client_id: client,
        subject: claims.sub,
        email: typeof claims.email === "string" ? claims.email : undefined,
        id_token: tokens.id_token,
        access_token: tokens.access_token,
        refresh_token: tokens.refresh_token,
        expires_at: Date.now() + (tokens.expires_in ?? 3600) * 1000,
        scopes: String(tokens.scope ?? "")
          .split(" ")
          .filter(Boolean),
      }
      checkGrant(a)
      return a
    },
  }
}

/** Pasted callback URLs may contain whitespace from terminal wrapping. */
function parse(address: string): URLSearchParams {
  const text = address.replace(/\s+/g, "").split("#", 1)[0]
  const at = text.indexOf("?")
  return new URLSearchParams(at >= 0 ? text.slice(at + 1) : text)
}

/** Fall back to an ephemeral loopback port if the usual callback port is busy. */
function listen(onCallback: (path: string) => boolean): Promise<Server> {
  const server = createServer((req, res) => {
    if (req.method !== "GET" || req.url?.split("?")[0] !== "/auth/callback") {
      res.writeHead(404).end()
      return
    }
    if (!onCallback(req.url)) {
      res
        .writeHead(400)
        .end(
          "This callback does not match the active login. Return to the application and use its login link.",
        )
      return
    }
    res
      .writeHead(200, { "content-type": "text/html; charset=utf-8" })
      .end(
        "<p>Callback received. You can close this tab and return to the application to check the sign-in result.</p>",
      )
  })
  return new Promise<Server>((ok, fail) => {
    server.once("error", () => {
      server.removeAllListeners("error")
      server.once("error", fail)
      server.listen(0, "127.0.0.1", () => ok(server))
    })
    server.listen(1455, "127.0.0.1", () => ok(server))
  })
}

type Tokens = {
  access_token?: string
  refresh_token?: string
  id_token?: string
  expires_in?: number
  scope?: string
}

async function token(transport: Transport, form: Record<string, string>): Promise<Tokens> {
  const send = transport.fetch ?? fetch
  const res = await send(`${issuer}/api/accounts/oauth/token`, {
    method: "POST",
    redirect: "error",
    headers: { "content-type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams(form),
    signal: AbortSignal.timeout(30_000),
  })
  const body = await res.json().catch(() => ({}))
  if (!res.ok) {
    const action = form.grant_type === "refresh_token" ? "renewal" : "sign-in"
    const summary = `OpenAI refused the ${action}: HTTP ${res.status}`
    throw new SignInError(summary, res.status, body?.error, body?.error_description)
  }
  return body
}

async function checkIdToken(
  transport: Transport,
  jwt: string | undefined,
  client: string,
  nonce: string,
): Promise<Record<string, unknown> & { sub: string }> {
  const parts = jwt?.split(".") ?? []
  if (parts.length !== 3) throw new Error("OpenAI's answer had no ID token")
  const [head, payload, sig] = parts
  // A JSON error would quote the token or response it came from.
  let header, claims
  try {
    header = JSON.parse(Buffer.from(head, "base64url").toString())
    claims = JSON.parse(Buffer.from(payload, "base64url").toString())
  } catch {}
  if (!isObject(header) || !isObject(claims)) throw new Error("OpenAI's ID token couldn't be read")
  if (header.alg !== "RS256") throw new Error("the ID token isn't signed as expected")
  const send = transport.fetch ?? fetch
  const res = await send(`${issuer}/.well-known/jwks.json`, {
    redirect: "error",
    signal: AbortSignal.timeout(30_000),
  })
  const keys = (await res.json().catch(() => undefined))?.keys
  if (!res.ok || !Array.isArray(keys)) throw new Error("OpenAI's signing keys couldn't be read")
  const jwk = (keys as { kid?: string }[]).find((k) => k.kid === header.kid)
  if (!jwk) throw new Error("the ID token is signed with a key OpenAI doesn't publish")
  const good = verify(
    "RSA-SHA256",
    Buffer.from(`${head}.${payload}`),
    createPublicKey({ key: jwk as never, format: "jwk" }),
    Buffer.from(sig, "base64url"),
  )
  const audience = Array.isArray(claims.aud) ? claims.aud : [claims.aud]
  if (
    !good ||
    claims.iss !== issuer ||
    !audience.includes(client) ||
    claims.nonce !== nonce ||
    typeof claims.exp !== "number" ||
    !(claims.exp * 1000 > Date.now()) ||
    typeof claims.sub !== "string"
  )
    throw new Error("the ID token didn't check out; try signing in again")
  return { ...claims, sub: claims.sub }
}

function checkGrant(account: Account) {
  if (!account.scopes?.includes(planScope) || !account.access_token || !account.refresh_token)
    throw new Error("ChatGPT plan access was not granted")
}

/** Refresh under the caller's account lock and persist the returned rotation before reuse. */
export async function refresh(account: Account, transport: Transport = {}): Promise<Account> {
  if (!account.refresh_token) throw new Error("ChatGPT sign-in is required")
  const tokens = await token(transport, {
    grant_type: "refresh_token",
    client_id: account.client_id,
    refresh_token: account.refresh_token,
    resource: "https://api.openai.com/v1",
  })
  const next = {
    ...account,
    access_token: tokens.access_token,
    refresh_token: tokens.refresh_token ?? account.refresh_token,
    id_token: tokens.id_token ?? account.id_token,
    expires_at: Date.now() + (tokens.expires_in ?? 3600) * 1000,
    scopes: tokens.scope === undefined ? account.scopes : tokens.scope.split(" "),
  }
  checkGrant(next)
  return next
}

/** Revoke a rotating token. Forget local tokens even when OpenAI cannot confirm revocation. */
export async function revoke(a: Account, transport: Transport = {}): Promise<boolean> {
  const send = transport.fetch ?? fetch
  let revoked = !a.refresh_token
  for (let attempt = 0; !revoked && attempt < 3; attempt++) {
    try {
      const res = await send(`${issuer}/api/accounts/oauth/revoke`, {
        method: "POST",
        redirect: "error",
        headers: { "content-type": "application/x-www-form-urlencoded" },
        body: new URLSearchParams({
          token: a.refresh_token!,
          token_type_hint: "refresh_token",
          client_id: a.client_id,
        }),
        signal: AbortSignal.timeout(15_000),
      })
      void res.body?.cancel().catch(() => {})
      if (res.ok) revoked = true
      else if (res.status < 500) break
    } catch {}
    if (!revoked) await new Promise((ok) => setTimeout(ok, 500 * 2 ** attempt))
  }
  return revoked
}

/** Visible models for this specific account, in the order the service provides. */
export async function models(
  accessToken: string,
  transport: Transport = {},
): Promise<{ slug: string; name: string }[]> {
  const send = transport.fetch ?? fetch
  const res = await send("https://api.openai.com/v1/models", {
    headers: { authorization: `Bearer ${accessToken}` },
    redirect: "error",
    signal: AbortSignal.timeout(30_000),
  })
  if (!res.ok) {
    void res.body?.cancel().catch(() => {})
    throw new Error(`HTTP ${res.status}`)
  }
  const body = await res.json().catch(() => {
    throw new Error("OpenAI's model list couldn't be read")
  })
  return (body?.models ?? [])
    .filter((m: { visibility?: string }) => m.visibility === "list")
    .map((m: { slug: string; display_name?: string }) => ({ slug: m.slug, name: m.display_name ?? m.slug }))
}
