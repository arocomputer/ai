# Aro AI

Stream a model turn from TypeScript on Bun or Node.js 24+. Send messages and tool
definitions, receive text, usage and proposed calls. Your application chooses
what to execute and when to stop. No runtime dependencies or Aro account.

## Install

Install the compiled 0.1.0 snapshot directly from this repository with Bun or npm.
Both commands pin the same package commit.

```sh
bun add https://codeload.github.com/arocomputer/ai/tar.gz/421252b24b52c1444ae1c5cb998c077febd92fab
# or
npm install https://codeload.github.com/arocomputer/ai/tar.gz/421252b24b52c1444ae1c5cb998c077febd92fab
```

Once published, use `bun add @arocomputer/ai` or `npm install @arocomputer/ai`.

From a checkout, run `bun install --frozen-lockfile` and `npm pack` to build a
local installable tarball. Run `npm run check` and `npm test` to check the source
and exercise offline fixtures in both runtimes.

## Stream a turn

Set `MODEL` to an available model ID and provide your own API key.
This example makes a billable request to OpenAI.

```ts
import { connect } from "@arocomputer/ai"

const ai = connect({
  provider: "openai",
  model: process.env.MODEL!,
  apiKey: process.env.OPENAI_API_KEY!,
})

const reply = await ai.complete({
  messages: [{ role: "user", text: "What is a merge base?" }],
  onText: (delta) => process.stdout.write(delta),
})
if (reply.incomplete) throw new Error(reply.incomplete)
console.log(reply.message.text, reply.usage)
```

| Provider | Default protocol | Credential |
| --- | --- | --- |
| `openai` | Responses | API key |
| `anthropic` | Messages | API key |
| `custom` | Chat Completions | Key or empty string for a local server. Supply a trusted `baseURL` such as `http://127.0.0.1:11434/v1` |
| `chatgpt` | Responses | Authorized ChatGPT plan access token. Set an app-specific tool `namespace` |

Specify `protocol` as `responses`, `anthropic` or `chat` for a custom service.
Keys can be strings or async functions. A function receives `false` on the
first request and `true` for one renewal after a 401. Requests reject redirects.
Pass an AbortSignal as `signal` to cancel a turn. Applications can supply a trusted
`fetch` implementation to bound response sizes and enforce their network policy.

## Tools

```ts
import type { Message } from "@arocomputer/ai"

const messages: Message[] = [{ role: "user", text: "What time is it in UTC?" }]
const tools = [{
  name: "utc", description: "Current UTC time",
  parameters: { type: "object", properties: {}, additionalProperties: false },
}]
const turn = await ai.complete({ messages, tools })
if (turn.incomplete) throw new Error(turn.incomplete)
messages.push(turn.message)
for (const call of turn.message.calls) {
  if (call.name !== "utc" || JSON.stringify(JSON.parse(call.arguments)) !== "{}")
    throw new Error("Unexpected tool call")
  messages.push({ role: "tool", id: call.id, name: call.name, output: new Date().toISOString() })
}
if (turn.message.calls.length) console.log((await ai.complete({ messages, tools })).message.text)
```

Never run a tool from a partial stream. Validate every call and enforce the
application's permissions. Keep the returned assistant message intact when
continuing the conversation. It may carry signed or encrypted provider data.
Usage is provider-reported. Missing counts default to zero.

## Discover models

`source` is the [models.dev](https://models.dev) catalog URL. The library never
downloads the catalog implicitly. You can cache the document or use a reviewed
snapshot in CI.

```ts
import { find, parseCatalog, source } from "@arocomputer/ai"

const response = await fetch(source)
if (!response.ok) throw new Error("Catalog unavailable")
const catalog = parseCatalog(await response.json())
const model = find(catalog, "openai/" + process.env.MODEL)
console.log(model.protocol, model.tools, model.context, model.cost)
```

The catalog describes possible endpoints and environment variable names.
Treat these as untrusted metadata. Choose trusted destinations and credentials
in your application. Account permissions and actual prices come from the provider.

## ChatGPT plan access

For eligible [local open-source clients](https://developers.openai.com/siwc/token-sharing-open-source),
`@arocomputer/ai/chatgpt` provides `begin`, `refresh`, `models` and `revoke`.
Pass your app name, persistent opaque per-host ID and optional previous account
to `begin({ app, hostId, previous })`. Open the returned URL in the system browser.
Pass the address from `await attempt.callback` to `await attempt.finish(address)`,
and call `attempt.close()` in a finally block. Keep URLs and credentials private.

Store each returned account securely under its own registration and subject.
Serialize refreshes, persist the rotated account before releasing the lock,
and clear credentials on sign-out even when revocation fails. Use `models` with
an access token to discover that account's eligible models. Never import a
credential from another application. No Claude subscription tokens are supported.

## License

Apache-2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE) for attribution.
