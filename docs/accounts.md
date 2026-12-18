# Connect an account

Choose the connection that matches how the user pays. Let each user
authorize their own account. Keep credentials local to the application,
separate from prompts, transcripts and logs.

| Account | How to connect | What covers the request |
| --- | --- | --- |
| ChatGPT | [Sign in from an eligible app](chatgpt.md) | Eligible plan access under OpenAI’s requirements |
| OpenCode Go | [Use the subscriber’s key](#use-opencode-go) | Go limits for coding agents, with optional paid overage |
| Ollama Cloud | [Use an Ollama key](#use-ollama-cloud) | Included or purchased usage credits |
| OpenRouter | [Authorize an API key](#sign-in-with-openrouter) | The user’s OpenRouter credits |

## Use OpenCode Go

[Go supports other coding agents](https://opencode.ai/docs/go/) that
send typical coding requests. Use your own app name and version for
`userAgent`. Generate an opaque `session` ID once per conversation and
reuse it across turns. Ai sends it as `x-opencode-session`. Choose the
bare ID of an available text model. The preset defaults to Chat Completions.
For [other supported routes](https://opencode.ai/docs/console/harnesses/#base-urls),
pass `protocol: "responses"` or `protocol: "anthropic"`. Ai uses the Go
endpoint for the selected protocol.

```ts
import { connect, openCodeGoUsage } from "@arocomputer/ai"

const apiKey = process.env.OPENCODE_API_KEY
if (!apiKey) throw new Error("Set OPENCODE_API_KEY or supply a credential function")
const ai = connect({
  provider: "opencode-go",
  userAgent: "preview-reviewer/1.0",
  model: process.env.MODEL!,
  apiKey,
  timeout: 30_000,
})

const { rolling, weekly, monthly } = await openCodeGoUsage(apiKey)
if ([rolling, weekly, monthly].some(m => m.status === "rate-limited"))
  throw new Error("Check Go usage before continuing")

const session = crypto.randomUUID()
const reply = await ai.complete({
  session,
  messages: [{ role: "user", text: "Explain why JSON.stringify({ port: undefined }) drops the port." }],
})
if (reply.outcome === "text") console.log(reply.message.text)
```

## Reuse a saved key

Supply the same [credential function](providers.md#renew-a-credential)
to `connect` and `openCodeGoUsage`. Ai calls it with `false` for the first
attempt and once with `true` after a 401. Your application decides where
to read the key and how to rotate it. An empty or malformed Go key fails
before Ai sends the prompt.

The [plan example](../examples/plans.ts) reads `OPENCODE_API_KEY` by default.
To use a file saved by `diffuse auth login` for the Go preset, run this
from a trusted Ai checkout after building it.

```sh
node examples/plans.ts --auth-file "$HOME/.diffuse/auth.json"
```

The example reads only the `opencode-go` entry, formatted as
`{"opencode-go":{"api_key":"…"}}`. It also accepts Diffuse’s older
`{"type":"api","key":"…"}` entries. Accounts with additional fields such
as a custom base URL are refused to avoid sending a key to the wrong host.
 You can reuse the
[key supplier](../examples/key.ts) in your application by calling
`keyFile(path, provider)` with the matching provider ID. A missing entry
stops the request, even if another account is available. The process can
read the whole file, so share it only with applications you trust.

Adjust the path if you set `DIFFUSE_HOME`. Only give the example a trusted
absolute path. The [file reader](../examples/key.ts) checks ownership and
permissions on macOS and Linux. The file is unencrypted. Ai itself never
searches your home directory or imports another application's credentials.

The example sends the key only to the Go usage endpoint. It exits with
code 2 if any window is rate-limited. The meter is a snapshot.
If the workspace enables balance spending, requests can still incur costs.
Review the workspace’s privacy settings and [terms](https://opencode.ai/legal/terms-of-service/)
before sending code. Never redistribute a key or resell account access.

## Use Ollama Cloud

Set `provider: "ollama-cloud"`, an [Ollama API key](https://docs.ollama.com/cloud)
and a cloud model ID. The [cloud endpoint](https://docs.ollama.com/openai)
is separate from the local `ollama` preset. Check [plan credits and
billing](https://ollama.com/pricing) before enabling automatic retries.
A local Ollama server can also forward cloud model requests. Choose a
locally installed model when your application must stay offline.

## Sign in with OpenRouter

[OpenRouter’s PKCE flow](https://openrouter.ai/docs/use-cases/oauth-pkce)
creates a user-controlled API key. In a terminal, run
[openrouter.ts](../examples/openrouter.ts) with `MODEL` set. Open the
printed link and enter the single-use authorization code. The example
makes one billable request and keeps the key in memory. Revoke the key
in OpenRouter after the demo.

For a browser callback, create one attempt per user session. Open
`attempt.url` in the browser and pass the complete returned URL to
`finish` on the same attempt.

```ts
import { beginOpenRouter, connect } from "@arocomputer/ai"

export async function authorize(
  redirect: (url: string) => Promise<string>,
  model: string,
) {
  const attempt = beginOpenRouter({
    callbackURL: "https://example.com/auth/openrouter",
    label: "Preview",
  })
  const key = await attempt.finish(await redirect(attempt.url))
  return connect({ provider: "openrouter", apiKey: key, model })
}
```

Use your own HTTPS callback or an HTTP localhost listener. Ai checks the
callback origin, path and state before exchanging the code. Start a fresh
attempt if the exchange fails. Your application owns the callback server,
browser launch, cancellation and secure storage of the issued key.

## Gemini and Claude

Use a [Gemini Developer API key](https://ai.google.dev/gemini-api/docs/openai)
with `google`. Google’s [Gemini CLI terms](https://geminicli.com/docs/resources/tos-privacy/)
explicitly prohibit third-party access through Gemini CLI OAuth. A Google AI
subscription alone does not authorize this integration.

Use an API key with `anthropic`. [Anthropic’s terms for Claude Code](https://code.claude.com/docs/en/legal-and-compliance)
prohibit offering Claude.ai login in third-party applications. Ai leaves
Claude Code and Gemini CLI credentials untouched.
