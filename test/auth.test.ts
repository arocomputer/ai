// Check authorization without a browser, real account or API request.
import assert from "node:assert/strict"
import { test } from "node:test"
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
