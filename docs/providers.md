# Connect a provider

Choose where to send requests, then call `connect` with a model ID and
credentials for that provider. Your app reads the environment variables.
You can reuse the client across conversations.

| Provider | Default API | Supply |
| --- | --- | --- |
| `openai` | Responses | OpenAI API key |
| `anthropic` | Messages | Anthropic API key |
| `google` | Chat Completions | [Gemini API key](https://ai.google.dev/gemini-api/docs/openai) |
| `openrouter` | Chat Completions | API key or [user sign-in](accounts.md#sign-in-with-openrouter) |
| `opencode-go` | Chat Completions | [Go key, user agent and session](accounts.md#use-opencode-go) |
| `llama.cpp` | Chat Completions | [Local server](#local-servers) at `127.0.0.1:8080`, model alias and `apiKey: ""` unless authentication is enabled |
| `ollama` | Chat Completions | Local server at `127.0.0.1:11434`, usually `apiKey: ""` |
| `ollama-cloud` | Chat Completions | [Ollama Cloud key](accounts.md#use-ollama-cloud) |
| `azure` | Responses | Resource URL, deployment name and Azure API key |
| `amazon-bedrock` | Chat Completions | Regional URL and Bedrock API key |
| `custom` | Chat Completions | Trusted `baseURL` and key, or `""` for a server that needs none |
| `chatgpt` | Responses | Eligible plan token and an app-specific `namespace` |

Presets other than OpenAI, Anthropic, ChatGPT and custom servers require
the current source build. Check [account access](accounts.md)
before using a subscription. Each preset uses the provider's compatible
endpoint. Model features can differ from its native API.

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

Keep keys on the server or in a local user's secure store. For ChatGPT plan
access, [add ChatGPT sign-in](chatgpt.md). The Anthropic connection requires
an API key. Claude subscription tokens are unsupported.

### Set the effort on Claude

`effort` takes the level your model supports, such as `low`, `high` or
`max`. Ai sends it unchanged with adaptive thinking turned on, so Claude
decides how much to think. Thinking counts toward `maxOutput`.

This needs Claude Opus 4.6, Sonnet 4.6 or a later model. Earlier ones reject
the request, so leave `effort` out. See [Anthropic's effort
levels](https://platform.claude.com/docs/en/build-with-claude/effort).

## Local servers

To use [llama.cpp](https://github.com/ggml-org/llama.cpp/tree/master/tools/server),
start `llama-server` with a GGUF file on your machine. Give the model an
alias so your app can refer to it by name.

```sh
llama-server -m /path/to/model.gguf --alias local --host 127.0.0.1 --port 8080
```

With the current source build, save this as `local.mts`. The preset uses
`http://127.0.0.1:8080/v1` and streaming Chat Completions by default.
An empty key sends no authorization header.

```ts
import { connect } from "@arocomputer/ai"

const ai = connect({ provider: "llama.cpp", model: "local", apiKey: "" })

const reply = await ai.complete({
  messages: [{ role: "user", text: "Explain what a preview server does in one sentence." }],
  signal: AbortSignal.timeout(60_000),
})
if (reply.outcome !== "text") throw new Error(reply.stopReason ?? reply.outcome)
console.log(reply.message.text)
```

Run `bun local.mts` or `node local.mts`. If you changed the port, pass
`baseURL: "http://127.0.0.1:9000/v1"` with your port. If you enabled
authentication, pass the server key as `apiKey`.

For tool calls, choose a model and chat template that support them.
On llama.cpp builds with a Responses endpoint, set `protocol: "responses"`
to use it. The preset handles [named tool choices](tools.md#choose-a-tool)
on builds that reject the standard Responses selection format.

## Custom endpoints

Use `custom` for another compatible server or gateway. Set `model` to an
ID it serves. For example, to use the same script with a Chat Completions
server on port 1234, replace the client setup with this code.

```ts
import { connect } from "@arocomputer/ai"

const ai = connect({
  provider: "custom",
  baseURL: "http://127.0.0.1:1234/v1",
  protocol: "chat",
  model: "your-model-id",
  apiKey: "",
})
```

Supply the API root including any prefix such as `/v1`. Ai appends the
route once. If you see a 404, check which route your server exposes.

| Protocol | Route added to `baseURL` |
| --- | --- |
| `chat` (default) | `/chat/completions` |
| `responses` | `/responses` |
| `anthropic` | `/messages` |

Both `custom` and `llama.cpp` accept these protocols. Ai uses the one
you select and never probes other endpoints. For a remote gateway,
use a trusted HTTPS root and supply its own key.

## Azure and Bedrock

For [Azure OpenAI](https://learn.microsoft.com/en-us/azure/ai-foundry/openai/api-version-lifecycle),
set `baseURL` to `https://RESOURCE.openai.azure.com/openai/v1` with your
resource name. Set `model` to the deployment name.

For [Bedrock](https://docs.aws.amazon.com/bedrock/latest/userguide/inference-chat-completions.html),
use `https://bedrock-runtime.REGION.amazonaws.com/openai/v1` or
`https://bedrock-mantle.REGION.api.aws/v1` with your region. Choose a model
that supports streaming Chat Completions on that endpoint. This preset
uses a Bedrock bearer key. It doesn't support AWS SigV4 signing.

The presets check the URL format. Verify your own resource and region
before supplying a key. For a different compatible gateway use `custom`.

## Renew a credential

For expiring credentials, pass an async function as `apiKey`. Ai calls
it with `false` for the first request. After an HTTP 401, Ai calls it
with `true` and tries once more. Return the refreshed key or throw. If
a service rotates refresh tokens, serialize renewal per account and
persist the replacement before handing it to another request.

## Control where requests go

Select trusted endpoints in application code. If you use a URL from a user or
[catalog entry](catalog.md), you may send credentials and prompts to the
wrong host. Use HTTPS for remote providers. Ai rejects redirects. If
you supply a custom `fetch`, enforce the same redirect policy and honor
the request's abort signal. The [offline example](../test/consumer/tools.ts)
uses this option to avoid network requests.
