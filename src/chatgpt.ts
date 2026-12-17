// ChatGPT plan authorization for local applications. The caller owns account storage,
// refresh serialization and the per-installation host ID. No files are read here.
import { createHash, createPublicKey, randomBytes, verify } from "node:crypto"
import { createServer, type Server } from "node:http"
import type { AddressInfo } from "node:net"

/** Use the OpenAI issuer. Tests may supply a loopback server. */
function authority(testOrigin?: string): string {
  if (!testOrigin) return issuer
  const url = new URL(testOrigin)
  if (url.origin !== testOrigin || url.protocol !== "http:" || url.hostname !== "127.0.0.1")
    throw new Error("The test issuer must be a loopback origin")
  return url.origin
}

const issuer = "https://auth.openai.com"
const scopes = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"
const planScope = "chatgpt.tokens.use.direct"
export const usagePage = "https://chatgpt.com/settings/usage"

/** The saved sign-in. Tokens are gone after signing out; the client id stays for next time. */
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

/** A sign-in in progress: the address to open, and how to finish it. */
export type Attempt = {
  url: string
  /** The 127.0.0.1 port the browser returns to. */
  port: number
  /** Resolves when the browser comes back to the 127.0.0.1 callback. */
  callback: Promise<string>
  /** Finishes with the address the browser landed on, from the callback or pasted. */
  finish(address: string): Promise<Account>
  close(): void
}

/** A pasted callback can be corrected without replacing the active OAuth attempt. */
export class CallbackError extends Error {}

/** Starts a sign-in: listens on a loopback port and builds the authorization address. */
export async function begin(options: {
  app: string
  hostId: string
  previous?: Account
  testOrigin?: string
}): Promise<Attempt> {
  const { app, hostId, previous } = options
  if (!app.trim() || !hostId.trim()) throw new Error("An application name and stable host ID are required")
  const origin = authority(options.testOrigin)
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
    url: `${origin}/api/accounts/authorize?${params}`,
    port,
    callback,
    close: () => server.close(),
    async finish(address) {
      if (used) throw new CallbackError("This attempt has already completed")
      const q = parse(address)
      if (!q.get("state") && /^(https:\/\/)?[\w.-]*(openai|chatgpt)\.com\//i.test(address.trim()))
        throw new CallbackError(`that is OpenAI's own page, where the sign-in isn't finished yet; approve there first. The address to paste starts with ${redirect}`)
      if (!q.get("state")) throw new CallbackError("that address has no sign-in state; copy the full callback URL from the browser's address bar")
      if (q.get("state") !== state) throw new CallbackError("that callback does not match this login; this login is still active, so use its link above and paste the complete callback URL")
      if (q.get("error") === "access_denied") throw new Error("the sign-in was declined, so this app can't use your ChatGPT plan")
      if (q.get("error")) throw new Error(`the sign-in failed: ${q.get("error_description") ?? q.get("error")}`)
      const code = q.get("code")
      if (!code) throw new CallbackError("that address has no sign-in code; paste the whole address the browser landed on")
      const client = previous?.client_id ?? q.get("client_id")
      if (!client || client === "dynamic_agent_client") throw new Error("OpenAI didn't register this app; try signing in again")
      if (previous && q.get("client_id") && q.get("client_id") !== previous.client_id) throw new Error("the sign-in came back for a different registration; try again")
      used = true
      const tokens = await token(origin, { grant_type: "authorization_code", client_id: client, code, code_verifier: verifier, redirect_uri: redirect, resource: "https://api.openai.com/v1" })
      const claims = await checkIdToken(origin, tokens.id_token, client, nonce)
      if (previous && previous.subject !== claims.sub) throw new Error("that is a different ChatGPT account; sign out first to switch accounts")
      const a: Account = {
        client_id: client,
        subject: claims.sub,
        email: typeof claims.email === "string" ? claims.email : undefined,
        id_token: tokens.id_token,
        access_token: tokens.access_token,
        refresh_token: tokens.refresh_token,
        expires_at: Date.now() + (tokens.expires_in ?? 3600) * 1000,
        scopes: String(tokens.scope ?? "").split(" ").filter(Boolean),
      }
      checkGrant(a)
      return a
    },
  }
}

/**
 * Reads a callback address, or just its query, into parameters. An address holds no spaces, so
 * any are dropped: one copied across wrapped lines arrives with them.
 */
function parse(address: string): URLSearchParams {
  const text = address.replace(/\s+/g, "").split("#", 1)[0]
  const at = text.indexOf("?")
  return new URLSearchParams(at >= 0 ? text.slice(at + 1) : text)
}

/**
 * Listens on 127.0.0.1, port 1455 if free, answering /auth/callback with a page to close. The
 * listener never keeps ask running by itself, so an abandoned sign-in can't hold it open.
 */
function listen(onCallback: (path: string) => boolean): Promise<Server> {
  const server = createServer((req, res) => {
    if (req.method !== "GET" || req.url?.split("?")[0] !== "/auth/callback") {
      res.writeHead(404).end()
      return
    }
    if (!onCallback(req.url)) {
      res.writeHead(400).end("This callback does not match the active login. Return to the application and use its login link.")
      return
    }
    res.writeHead(200, { "content-type": "text/html; charset=utf-8" }).end("<p>Callback received. You can close this tab and return to the application to check the sign-in result.</p>")
  })
  return new Promise<Server>((ok, fail) => {
    server.once("error", () => {
      server.removeAllListeners("error")
      server.once("error", fail)
      server.listen(0, "127.0.0.1", () => ok(server))
    })
    server.listen(1455, "127.0.0.1", () => ok(server))
  }).then((s) => (s.unref(), s))
}

type Tokens = { access_token?: string; refresh_token?: string; id_token?: string; expires_in?: number; scope?: string }

/** Posts a form to the token endpoint and returns its tokens, or throws its error code. */
async function token(origin: string, form: Record<string, string>): Promise<Tokens> {
  const res = await fetch(`${origin}/api/accounts/oauth/token`, {
    method: "POST",
    redirect: "error",
    headers: { "content-type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams(form),
    signal: AbortSignal.timeout(30_000),
  })
  const body = await res.json().catch(() => ({}))
  if (!res.ok) {
    const err = new Error(`OpenAI refused the ${form.grant_type === "refresh_token" ? "renewal" : "sign-in"}: ${body.error_description ?? body.error ?? `HTTP ${res.status}`}`)
    ;(err as Error & { code?: string }).code = body.error
    throw err
  }
  return body
}

/** Verifies an ID token's RS256 signature against OpenAI's keys, and its issuer, audience, expiry and nonce. */
async function checkIdToken(origin: string, jwt: string | undefined, client: string, nonce: string): Promise<Record<string, unknown> & { sub: string }> {
  const parts = jwt?.split(".") ?? []
  if (parts.length !== 3) throw new Error("OpenAI's answer had no ID token")
  const [head, payload, sig] = parts
  const header = JSON.parse(Buffer.from(head, "base64url").toString())
  const claims = JSON.parse(Buffer.from(payload, "base64url").toString())
  if (header.alg !== "RS256") throw new Error("the ID token isn't signed as expected")
  const { keys } = await (await fetch(`${origin}/.well-known/jwks.json`, { redirect: "error", signal: AbortSignal.timeout(30_000) })).json()
  const jwk = (keys as { kid?: string }[]).find((k) => k.kid === header.kid)
  if (!jwk) throw new Error("the ID token is signed with a key OpenAI doesn't publish")
  const good = verify("RSA-SHA256", Buffer.from(`${head}.${payload}`), createPublicKey({ key: jwk as never, format: "jwk" }), Buffer.from(sig, "base64url"))
  const audience = Array.isArray(claims.aud) ? claims.aud : [claims.aud]
  if (!good || claims.iss !== issuer || !audience.includes(client) || claims.nonce !== nonce || !(claims.exp * 1000 > Date.now()) || typeof claims.sub !== "string")
    throw new Error("the ID token didn't check out; try signing in again")
  return claims
}


function checkGrant(account: Account) {
  if (!account.scopes?.includes(planScope) || !account.access_token || !account.refresh_token)
    throw new Error("ChatGPT plan access was not granted")
}

/** Refresh under the caller's account lock and persist the returned rotation before reuse. */
export async function refresh(account: Account, testOrigin?: string): Promise<Account> {
  if (!account.refresh_token) throw new Error("ChatGPT sign-in is required")
  const tokens = await token(authority(testOrigin), {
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
export async function revoke(a: Account, testOrigin?: string): Promise<boolean> {
  const origin = authority(testOrigin)
  let revoked = !a.refresh_token
  for (let attempt = 0; !revoked && attempt < 3; attempt++) {
    try {
      const res = await fetch(`${origin}/api/accounts/oauth/revoke`, {
        method: "POST",
        redirect: "error",
        headers: { "content-type": "application/x-www-form-urlencoded" },
        body: new URLSearchParams({ token: a.refresh_token!, token_type_hint: "refresh_token", client_id: a.client_id }),
        signal: AbortSignal.timeout(15_000),
      })
      if (res.ok) revoked = true
      else if (res.status < 500) break
    } catch {}
    if (!revoked) await new Promise((ok) => setTimeout(ok, 500 * 2 ** attempt))
  }
  return revoked
}

/** Visible models for this specific account, in the order the service provides. */
export async function models(accessToken: string, testOrigin?: string): Promise<{ slug: string; name: string }[]> {
  const base = testOrigin ? authority(testOrigin) : "https://api.openai.com"
  const res = await fetch(`${base}/v1/models`, {
    headers: { authorization: `Bearer ${accessToken}` },
    redirect: "error",
    signal: AbortSignal.timeout(30_000),
  })
  if (!res.ok) throw new Error(`HTTP ${res.status}`)
  const body = await res.json()
  return (body.models ?? [])
    .filter((m: { visibility?: string }) => m.visibility === "list")
    .map((m: { slug: string; display_name?: string }) => ({ slug: m.slug, name: m.display_name ?? m.slug }))
}
