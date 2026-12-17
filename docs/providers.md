# Connect a provider

Choose where to send requests, then call `connect` with a model ID and
credentials for that provider. Your app reads the environment variables.
You can reuse the client across conversations.

| Provider | Default API | Supply |
| --- | --- | --- |
| `openai` | Responses | OpenAI API key |
| `anthropic` | Messages | Anthropic API key |
| `custom` | Chat Completions | Trusted `baseURL` and key, or `""` for a server that needs none |
| `chatgpt` | Responses | Eligible plan token and an app-specific `namespace` |

## OpenAI and Anthropic

The [live example](first.md#stream-a-live-reply) uses OpenAI. To try it with
Anthropic, set `MODEL` to a Claude model ID and `ANTHROPIC_API_KEY` to your
Anthropic API key. In `preview.mts`, replace the import and OpenAI setup
with the code below. Keep the `const turn` line and everything after it.

```ts
import { connect } from "@arocomputer/ai"

const model = process.env.MODEL
const apiKey = process.env.ANTHROPIC_API_KEY
if (!model || !apiKey) throw new Error("Set MODEL and ANTHROPIC_API_KEY")

const ai = connect({ provider: "anthropic", model, apiKey })
```

Run `bun preview.mts` or `node preview.mts`. You should see an explanation
of why the preview moved to port `4174`. This request can incur charges.

Keep keys on the server or in a local user’s secure store. For ChatGPT plan
access, [add ChatGPT sign-in](chatgpt.md). The Anthropic connection requires
an API key. Claude subscription tokens are unsupported.

## Local servers

Start a local server that supports streaming Chat Completions. Set `MODEL`
to a model it serves. Save this as `local.mts` and adjust `baseURL` to match
your server, leaving off `/chat/completions`. Use an empty key only if your
server accepts unauthenticated requests.

```ts
import { connect } from "@arocomputer/ai"

const ai = connect({
  provider: "custom",
  baseURL: "http://127.0.0.1:11434/v1",
  model: process.env.MODEL!,
  apiKey: "",
})

const reply = await ai.complete({
  messages: [{ role: "user", text: "Explain what a preview server does." }],
  signal: AbortSignal.timeout(30_000),
})
if (reply.outcome !== "text") throw new Error(reply.stopReason ?? reply.outcome)
console.log(reply.message.text)
```

Run `bun local.mts` or `node local.mts`. You should see a short explanation
of what a preview server does. If the server returns a 404, check the API
root and protocol. The default for `custom` is `"chat"`. Use `"responses"`
or `"anthropic"` for servers that implement those protocols.

## Renew a credential

For expiring credentials, pass an async function as `apiKey`. Ai calls
it with `false` for the first request. After an HTTP 401, Ai calls it
with `true` and tries once more. Return the refreshed key or throw. If
a service rotates refresh tokens, serialize renewal per account and
persist the replacement before handing it to another request.

## Control where requests go

Select trusted endpoints in application code. A user-supplied URL or
[catalog entry](catalog.md) could send credentials and prompts to the
wrong host. Use HTTPS for remote providers. Ai rejects redirects. If
you supply a custom `fetch`, enforce the same redirect policy and honor
the request's abort signal. The [offline example](../examples/tools.ts)
uses this option to replace the network entirely.
