import assert from "node:assert/strict"
import { chmod, mkdtemp, rm, symlink, writeFile } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { test } from "node:test"
import { keyFile } from "../examples/key.ts"
import { connect } from "../ts/index.ts"
import { usage } from "../ts/providers/opencode.ts"

test("the usage meter rereads a rotated file once after 401", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "ai-keys-"))
  t.after(() => rm(dir, { recursive: true, force: true }))
  const path = join(dir, "fixture.key")
  await writeFile(path, "original", { mode: 0o600 })
  const seen: string[] = []
  await assert.rejects(
    usage(keyFile(path), {
      fetch: async (_, init) => {
        seen.push(new Headers(init.headers).get("authorization")!)
        await writeFile(path, "changed\n")
        return new Response("private", { status: 401 })
      },
    }),
    /HTTP 401/,
  )
  assert.deepEqual(seen, ["Bearer original", "Bearer changed"])
})

test("the example refuses relative paths, shared files, links and multiple keys", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "ai-files-"))
  t.after(() => rm(dir, { recursive: true, force: true }))
  const path = join(dir, "fixture.key")
  assert.throws(() => keyFile("relative.key"), /absolute/)
  await writeFile(path, "one\ntwo", { mode: 0o600 })
  await assert.rejects(keyFile(path)(), /single API key/)
  await chmod(path, 0o644)
  await assert.rejects(keyFile(path)(), /private file/)
  await writeFile(path, "single")
  await chmod(path, 0o600)
  await symlink(path, path + ".link")
  await assert.rejects(keyFile(path + ".link")())
})

test("missing Go credentials stop the request before any prompt leaves the client", async () => {
  const settings = { provider: "opencode-go", model: "fixture", app: "test/1" } as const
  assert.throws(() => connect("opencode-go/fixture", { ...settings, key: "" }), /Missing OpenCode Go key/)
  let requests = 0
  const ai = connect("opencode-go/fixture", {
    ...settings,
    key: async () => " ",
    fetch: async () => {
      requests++
      return new Response()
    },
  })
  await assert.rejects(ai.generate({ messages: [], session: "fixture" }), /Missing OpenCode Go key/)
  const stop = AbortSignal.abort()
  await assert.rejects(
    usage(async () => {
      requests++
      return "fixture"
    }, { signal: stop }),
    { name: "AbortError" },
  )
  assert.equal(requests, 0)
})

test("an account file yields only the named provider and can never be sent as a raw key", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "ai-accounts-"))
  t.after(() => rm(dir, { recursive: true, force: true }))
  const path = join(dir, "auth.json")
  const accounts = {
    opencode: { type: "api", key: "other" },
    "opencode-go": { api_key: "selected" },
  }
  await writeFile(path, JSON.stringify(accounts), { mode: 0o600 })
  const read = keyFile(path, "opencode-go")
  assert.equal(await read(), "selected")
  assert.equal(await keyFile(path, "opencode")(), "other")
  for (const entry of [
    { api_key: "private", base_url: "https://example.invalid" },
    { api_key: "private", type: "api", key: "other" },
    { type: "oauth", key: "private" },
  ]) {
    await writeFile(path, JSON.stringify({ "opencode-go": entry }))
    await assert.rejects(read(), /Missing saved API key/)
  }
  await assert.rejects(keyFile(path)(), /single API key/)
  await assert.rejects(keyFile(path, "openai")(), /Missing saved API key/)
  await writeFile(path, '{"opencode":{"key":"private",}')
  await assert.rejects(read(), { message: "Invalid auth.json" })
})
