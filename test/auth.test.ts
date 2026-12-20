// Check authorization without a browser, real account or API request.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { test } from "node:test"
import { connect } from "../ts/index.ts"
import { begin, CallbackError, models, refresh, revoke } from "../ts/providers/chatgpt.ts"

test("each sign-in has its own state and registers the caller's name", async () => {
  const auth = await begin({ app: "Reader", hostId: "test-host" })
  try {
    const params = new URL(auth.url).searchParams
    assert.equal(params.get("agent_name_hint"), "Reader")
    assert.equal(params.get("code_challenge_method"), "S256")
    await assert.rejects(auth.finish("?state=unrelated&code=bad"), CallbackError)
  } finally {
    auth.close()
  }
})

test("account calls go through the caller's transport to OpenAI's fixed addresses", async () => {
  const sent: string[] = []
  const transport = {
    fetch: async (url: string, init: RequestInit) => {
      sent.push(url)
      assert.equal(init.redirect, "error")
      if (url.endsWith("/token"))
        return Response.json({ access_token: "a2", refresh_token: "r2", scope: "chatgpt.tokens.use.direct" })
      if (url.endsWith("/models")) return Response.json({ models: [{ slug: "m", visibility: "list" }] })
      return new Response("")
    },
  }
  const account = { client_id: "c", subject: "s", access_token: "a1", refresh_token: "r1" }
  const next = await refresh(account, transport)
  assert.equal(next.refresh_token, "r2")
  assert.deepEqual(await models("a2", transport), [{ slug: "m", name: "m" }])
  assert.equal(await revoke(next, transport), true)
  assert.deepEqual(sent, [
    "https://auth.openai.com/api/accounts/oauth/token",
    "https://api.openai.com/v1/models",
    "https://auth.openai.com/api/accounts/oauth/revoke",
  ])
})

test("a refusal keeps OpenAI's explanation out of the message", async () => {
  const fetch = async () =>
    Response.json({ error: "invalid_grant", error_description: "Token for a@example.invalid" }, { status: 400 })
  await assert.rejects(refresh({ client_id: "c", subject: "s", refresh_token: "r" }, { fetch }), {
    name: "SignInError",
    message: "OpenAI refused the renewal: HTTP 400 (invalid_grant)",
    status: 400,
    code: "invalid_grant",
    detail: "Token for a@example.invalid",
  })
})

test("account calls release response bodies they don't read", async () => {
  let cancelled = 0
  const respond = (status: number) => ({
    fetch: async () => new Response(new ReadableStream({ cancel: () => { cancelled++ } }), { status }),
  })
  await assert.rejects(models("a", respond(400)), /HTTP 400/)
  assert.equal(await revoke({ client_id: "c", subject: "s", refresh_token: "r" }, respond(200)), true)
  assert.equal(cancelled, 2)
})

test("a pending sign-in keeps a command-line app running until it closes", () => {
  const source = new URL("../ts/providers/chatgpt.ts", import.meta.url).href
  // The timer can't hold the process open itself, so it fires only if the listener does.
  const code = `import(${JSON.stringify(source)}).then(async ({ begin }) => {
    const attempt = await begin({ app: "Reader", hostId: "h" })
    setTimeout(() => { console.log("waiting"); attempt.close() }, 50).unref()
  })`
  assert.equal(execFileSync(process.execPath, ["-e", code], { encoding: "utf8" }).trim(), "waiting")
})

test("a failed renewal isn't retried as if the model had failed", async () => {
  let requests = 0
  const client = connect("chatgpt/m", {
    namespace: "demo",
    retries: 2,
    key: async (renew) => {
      if (!renew) return "expired"
      const fetch = async () => new Response("", { status: 503 })
      return (await refresh({ client_id: "c", subject: "s", refresh_token: "r" }, { fetch })).access_token!
    },
    fetch: async () => {
      requests++
      return new Response("", { status: 401 })
    },
  })
  const turn = { messages: [{ role: "user" as const, text: "hello" }] }
  await assert.rejects(client.generate(turn), { name: "SignInError", status: 503 })
  assert.equal(requests, 1)
})

test("an unreadable answer from OpenAI is never quoted", async () => {
  const fetch = async () => new Response("PRIVATE")
  await assert.rejects(models("a", { fetch }), { message: "OpenAI's model list couldn't be read" })
  const id_token = [`{"alg":"RS256"}`, "PRIVATE", ""].map((part) => Buffer.from(part).toString("base64url")).join(".")
  const attempt = await begin({ app: "Reader", hostId: "h", fetch: async () => Response.json({ id_token }) })
  try {
    const state = new URL(attempt.url).searchParams.get("state")
    await assert.rejects(attempt.finish(`?state=${state}&code=x&client_id=c`), {
      message: "OpenAI's ID token couldn't be read",
    })
  } finally {
    attempt.close()
  }
})
