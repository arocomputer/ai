import assert from "node:assert/strict"
import { test } from "node:test"
import { createHash } from "node:crypto"
import { beginOpenRouter, connect, openCodeGoUsage } from "../src/index.ts"
import { stream } from "./stream.ts"

const answer = { choices: [{ delta: { content: "ok" }, finish_reason: "stop" }] }
const turn = { messages: [{ role: "user" as const, text: "test" }] }

test("compatible providers use their documented destinations and formats", async () => {
  for (const [provider, base] of [
    ["google", "https://generativelanguage.googleapis.com/v1beta/openai"],
    ["ollama", "http://127.0.0.1:11434/v1"],
    ["ollama-cloud", "https://ollama.com/v1"],
    ["openrouter", "https://openrouter.ai/api/v1"],
    ["amazon-bedrock", "https://bedrock-runtime.us-east-1.amazonaws.com/openai/v1"],
    ["amazon-bedrock", "https://bedrock-mantle.us-east-1.api.aws/v1"],
    ["azure", "https://demo.openai.azure.com/openai/v1"],
  ] as const) {
    const baseURL = provider === "amazon-bedrock" || provider === "azure" ? base : undefined
    const client = connect({
      provider,
      model: "demo",
      apiKey: provider === "ollama" ? "" : "test",
      baseURL,
      fetch: async (url, init) => {
        assert.equal(url, base + (provider === "azure" ? "/responses" : "/chat/completions"))
        assert.equal(
          new Headers(init.headers).get("authorization"),
          provider === "ollama" ? null : "Bearer test",
        )
        assert.equal(init.redirect, "error")
        return provider === "azure"
          ? stream({ type: "response.completed", response: { status: "completed" } })
          : stream(answer)
      },
    })
    assert.equal((await client.complete(turn)).outcome, "text")
    assert.throws(() =>
      connect({ provider, model: "demo", apiKey: "test", baseURL: "https://example.invalid/v1" }),
    )
  }
})

test("llama.cpp defaults to anonymous loopback Chat Completions", async () => {
  const client = connect({
    provider: "llama.cpp",
    model: "local",
    apiKey: "",
    fetch: async (url, init) => {
      assert.equal(url, "http://127.0.0.1:8080/v1/chat/completions")
      assert.equal(new Headers(init.headers).has("authorization"), false)
      assert.equal(init.redirect, "error")
      return stream(answer)
    },
  })
  assert.equal((await client.complete(turn)).message.text, "ok")
})

test("custom and llama.cpp reject remote HTTP before looking up a key", async () => {
  for (const provider of ["custom", "llama.cpp"] as const) {
    const client = connect({
      provider,
      baseURL: "http://example.invalid:8080/v1",
      model: "local",
      apiKey: async () => assert.fail("key lookup"),
      fetch: async () => assert.fail("network request"),
    })
    await assert.rejects(client.complete(turn), /trusted HTTPS/)
  }
})

test("OpenCode Go requires application and conversation identity before credentials", async () => {
  let calls = 0
  const settings = {
    provider: "opencode-go" as const,
    model: "fixture",
    apiKey: async () => {
      calls++
      return "demo"
    },
  }
  assert.throws(() => connect(settings), /userAgent/)
  const ai = connect({
    ...settings,
    userAgent: "test-agent/1.0",
    fetch: async (url, init) => {
      assert.equal(url, "https://opencode.ai/inference/go/openai/v1/chat/completions")
      const headers = new Headers(init.headers)
      assert.equal(headers.get("user-agent"), "test-agent/1.0")
      assert.equal(headers.get("x-opencode-session"), "session-1")
      return stream(answer)
    },
  })
  await assert.rejects(ai.complete(turn), /session/)
  assert.equal(calls, 0)
  await ai.complete({ ...turn, session: "session-1" })
  assert.equal(calls, 1)
})

test("OpenCode Go reports all three windows or rejects an incomplete response", async () => {
  const meter = { status: "ok", percent: 5, resetsAt: "2027-02-01T12:00:00Z" }
  const usage = { rolling: meter, weekly: meter, monthly: { ...meter, status: "rate-limited", percent: 100 } }
  assert.deepEqual(
    await openCodeGoUsage("test", {
      fetch: async (url, init) => {
        assert.equal(url, "https://opencode.ai/inference/go/v1/usage")
        assert.equal(new Headers(init.headers).get("authorization"), "Bearer test")
        return Response.json({ usage })
      },
    }),
    usage,
  )
  await assert.rejects(
    openCodeGoUsage("test", { fetch: async () => Response.json({ usage: { rolling: meter } }) }),
    /Invalid/,
  )
})

test("OpenRouter ties the callback, PKCE verifier and one exchange to the same attempt", async () => {
  const callbackURL = "http://localhost:5678/login"
  let calls = 0
  const signIn = beginOpenRouter({
    callbackURL,
    fetch: async (url, init) => {
      calls++
      assert.equal(url, "https://openrouter.ai/api/v1/auth/keys")
      assert.equal(init.redirect, "error")
      const body = JSON.parse(String(init.body))
      assert.equal(body.code, "demo")
      assert.equal(body.code_challenge_method, "S256")
      assert.equal(
        createHash("sha256").update(body.code_verifier).digest("base64url"),
        params.get("code_challenge"),
      )
      assert.ok(!signIn.url.includes(body.code_verifier))
      return Response.json({ key: "issued" })
    },
  })
  const params = new URL(signIn.url).searchParams
  const address = callbackURL + "?code=demo&state=" + params.get("state")
  for (const bad of [address + "x", address + "&code=other", address.replace("/login", "/wrong")])
    await assert.rejects(signIn.finish(bad), /callback/)
  assert.equal(calls, 0)
  assert.equal(await signIn.finish(address), "issued")
  await assert.rejects(signIn.finish(address), /already used/)
  assert.equal(calls, 1)
})

test("headless sign-in never forwards the provider's error body", async () => {
  const signIn = beginOpenRouter({ fetch: async () => new Response("sensitive", { status: 403 }) })
  assert.equal(new URL(signIn.url).searchParams.has("callback_url"), false)
  await assert.rejects(signIn.finish("code"), { message: "Document request failed with HTTP 403" })
})

test("Gemini replays thought signatures with the matching tool call only on the Google route", async () => {
  const signature = { google: { thought_signature: "opaque" } }
  const call = {
    index: 0,
    type: "function",
    id: "call",
    function: { name: "port", arguments: "{}" },
    extra_content: signature,
  }
  const bodies: any[] = []
  const settings = {
    model: "fixture",
    apiKey: "test",
    fetch: async (_: string, init: RequestInit) => {
      bodies.push(JSON.parse(String(init.body)))
      return bodies.length === 1
        ? stream({ choices: [{ delta: { tool_calls: [call] }, finish_reason: "tool_calls" }] })
        : stream(answer)
    },
  }
  const ai = connect({ ...settings, provider: "google" })
  const result = await ai.complete(turn)
  const messages = [
    ...turn.messages,
    result.message,
    { role: "tool" as const, id: "call", name: "port", output: "4173" },
  ]
  await ai.complete({ messages })
  await connect({ ...settings, provider: "openrouter" }).complete({ messages })
  assert.deepEqual(bodies[1].messages[1].tool_calls[0].extra_content, signature)
  assert.equal(bodies[2].messages[1].tool_calls[0].extra_content, undefined)
})

test("Go protocol selection keeps the subscriber key on the Go route", async () => {
  for (const protocol of ["responses", "anthropic"] as const) {
    const settings = {
      provider: "opencode-go" as const,
      protocol,
      apiKey: "test",
      userAgent: "demo/1.0",
      model: "demo",
    }
    assert.throws(
      () => connect({ ...settings, baseURL: "https://opencode.ai/inference/openai/v1" }),
      /Go requires/,
    )
    const ai = connect({
      ...settings,
      fetch: async (url, init) => {
        const headers = new Headers(init.headers)
        if (protocol === "responses") {
          assert.equal(url, "https://opencode.ai/inference/go/openai/v1/responses")
          assert.equal(headers.get("authorization"), "Bearer test")
          return stream({ type: "response.completed", response: { status: "completed" } })
        }
        assert.equal(url, "https://opencode.ai/inference/go/anthropic/v1/messages")
        assert.equal(headers.get("x-api-key"), "test")
        return stream({ type: "message_delta", delta: { stop_reason: "end_turn" } }, { type: "message_stop" })
      },
    })
    await ai.complete({ ...turn, session: "id" })
  }
})
