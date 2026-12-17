# Providers and credentials

Choose a model ID and credential that belong to the same account. Use
`connect` once, then pass each conversation to `complete` or `structured`.
The app reads its own environment variables.

| Provider | Default API | Supply |
| --- | --- | --- |
| `openai` | Responses | OpenAI API key |
| `anthropic` | Messages | Anthropic API key |
| `custom` | Chat Completions | Trusted `baseURL` and key, or `""` for a server that needs none |
| `chatgpt` | Responses | Eligible plan token and an app-specific `namespace` |

## OpenAI and Anthropic

[Your first turn](first.md#stream-a-live-reply) uses OpenAI. To run it
with Anthropic, set `MODEL` to a Claude model ID, read `ANTHROPIC_API_KEY`
and use this connection in place of the OpenAI setup.

```ts
import { connect } from "@arocomputer/ai"

const ai = connect({
  provider: "anthropic",
  model: process.env.MODEL!,
  apiKey: process.env.ANTHROPIC_API_KEY!,
})
```

Keep keys on the server or in a local user's secure store. For ChatGPT plan
access, follow [ChatGPT sign-in](chatgpt.md). Ai supports Anthropic API keys.
Claude subscription tokens are unsupported.

## Local servers

Start a Chat Completions server on your machine and set `MODEL` to a model
it serves. The base URL ends before `/chat/completions`.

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

For another compatible server set `protocol` to `"chat"`, `"responses"` or
`"anthropic"`. Check that it supports streaming and any tools or schemas
you intend to send. The [local example](../examples/local.ts) uses Chat.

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
