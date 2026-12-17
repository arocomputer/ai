// Check authorization without a browser, real account or API request.
import assert from "node:assert/strict"
import { test } from "node:test"
import { begin, CallbackError } from "../src/providers/chatgpt.ts"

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
