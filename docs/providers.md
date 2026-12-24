# Connect a provider

Choose where to send requests, then call `connect` with `provider/model`
and a key for that provider. Your app reads the environment variables.
You can reuse the client across conversations. Where this guide passes
`key: ""`, leave `Key` out in Go and `key` out in Rust.

| Provider | Default API | Supply |
| --- | --- | --- |
| `openai` | Responses | OpenAI API key |
| `anthropic` | Messages | Anthropic API key |
| `google` | Chat Completions | [Gemini API key](https://ai.google.dev/gemini-api/docs/openai) |
| `openrouter` | Chat Completions | API key or [user sign-in](accounts.md#sign-in-with-openrouter) |
| `opencode-go` | Chat Completions | [Go key, app name and session](accounts.md#use-opencode-go) |
| `llama.cpp` | Chat Completions | [Local server](#local-servers) at `127.0.0.1:8080`, model alias and `key: ""` unless authentication is enabled |
| `ollama` | Chat Completions | Local server at `127.0.0.1:11434`, usually `key: ""` |
| `ollama-cloud` | Chat Completions | [Ollama Cloud key](accounts.md#use-ollama-cloud) |
| `azure` | Responses | Resource URL, deployment name and Azure API key |
| `amazon-bedrock` | Chat Completions | Regional URL and Bedrock API key |
| `custom` | Chat Completions | Trusted `baseURL` and key, or `""` for a server that needs none |
| `chatgpt` | Responses | Eligible plan token and an app-specific `namespace` |

Check [account access](accounts.md) before using a subscription. Each preset uses the provider's compatible
endpoint. Model features can differ from its native API.

## OpenAI and Anthropic

The [live example](first.md#stream-a-live-reply) uses OpenAI. To try it with
Anthropic, set `MODEL` to a Claude model ID and `ANTHROPIC_API_KEY` to your
Anthropic API key. Replace the OpenAI connection with this one and keep the rest.

```ts
import { connect, user } from "@arocomputer/ai"

const model = process.env.MODEL
const key = process.env.ANTHROPIC_API_KEY
if (!model || !key) throw new Error("Set MODEL and ANTHROPIC_API_KEY")

const ai = connect(`anthropic/${model}`, { key })
```

```go
package preview

import (
	"os"

	"aro.computer/ai"
)

func Connect() (*ai.Client, error) {
	return ai.Connect("anthropic/"+os.Getenv("MODEL"), ai.Options{Key: os.Getenv("ANTHROPIC_API_KEY")})
}
```

```rs
use ai::{Client, Error, Options, connect};

pub fn claude() -> Result<Client, Error> {
    let model = std::env::var("MODEL").unwrap_or_default();
    let key = std::env::var("ANTHROPIC_API_KEY").unwrap_or_default();
    connect(
        &format!("anthropic/{model}"),
        Options {
            key: key.into(),
            ..Default::default()
        },
    )
}
```

Keep keys on the server or in a local user's secure store. For ChatGPT plan
access, [add ChatGPT sign-in](chatgpt.md). The Anthropic connection requires
an API key. Claude subscription tokens are unsupported.

## Set the effort on Claude

`effort` takes the level your model supports, such as `low`, `high` or
`max`. Ai sends it unchanged with adaptive thinking turned on, so Claude
decides how much to think. Thinking counts toward `maxTokens`.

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

Save this as `local.mts`, `main.go` or `src/main.rs`. The preset uses
`http://127.0.0.1:8080/v1` and streaming Chat Completions by default.
An empty key sends no authorization header.

```ts
import { connect, user } from "@arocomputer/ai"

const ai = connect("llama.cpp/local", { key: "" })

const reply = await ai.generate({
  messages: [user("Explain what a preview server does in one sentence.")],
  signal: AbortSignal.timeout(60_000),
})
if (reply.outcome !== "text") throw new Error(reply.outcome)
console.log(reply.text)
```

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"aro.computer/ai"
)

func main() {
	client, err := ai.Connect("llama.cpp/local", ai.Options{})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	reply, err := client.Generate(ctx, ai.Turn{
		Messages: []ai.Message{ai.User("Explain what a preview server does in one sentence.")},
	})
	if err != nil {
		log.Fatal(err)
	}
	if reply.Outcome != ai.OutcomeText {
		log.Fatal(reply.Outcome)
	}
	fmt.Println(reply.Text)
}
```

```rs
use std::time::Duration;

use ai::{Options, Outcome, Timeout, Turn, connect, user};

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let options = Options {
        timeout: Timeout::total(Duration::from_secs(60)),
        ..Default::default()
    };
    let client = connect("llama.cpp/local", options)?;

    let turn = Turn::new([user("Explain what a preview server does in one sentence.")]);
    let reply = client.generate(turn).await?;
    if reply.outcome != Outcome::Text {
        return Err(reply.outcome.as_str().into());
    }
    println!("{}", reply.text);
    Ok(())
}
```

Run `bun local.mts`, `node local.mts`, `go run .` or `cargo run`. If you changed the port, pass
`baseURL: "http://127.0.0.1:9000/v1"` with your port. If you enabled
authentication, pass the server key as `key`. In Go, set `BaseURL` and `Key`.
In Rust, set `base_url` and `key`.

For tool calls, choose a model and chat template that support them.
On llama.cpp builds with a Responses endpoint, set `protocol: "responses"`
to use it. The preset handles [named tool choices](tools.md#choose-a-tool)
on builds that reject the standard Responses selection format.

## Custom endpoints

Use `custom` for another compatible server or gateway. Follow `custom/` with a
model ID it serves, including any slashes. For example, to use the same script with a Chat Completions
server on port 1234, replace the client setup with this code.

```ts
import { connect, user } from "@arocomputer/ai"

const ai = connect("custom/your-model-id", {
  baseURL: "http://127.0.0.1:1234/v1",
  protocol: "chat",
  key: "",
})
```

```go
package preview

import "aro.computer/ai"

func Connect() (*ai.Client, error) {
	return ai.Connect("custom/your-model-id", ai.Options{
		BaseURL:  "http://127.0.0.1:1234/v1",
		Protocol: ai.ProtocolChat,
	})
}
```

```rs
use ai::{Client, Error, Options, Protocol, connect};

pub fn custom() -> Result<Client, Error> {
    let options = Options {
        base_url: "http://127.0.0.1:1234/v1".into(),
        protocol: Some(Protocol::Chat),
        ..Default::default()
    };
    connect("custom/your-model-id", options)
}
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
resource name. Use the deployment name as the model.

For [Bedrock](https://docs.aws.amazon.com/bedrock/latest/userguide/inference-chat-completions.html),
use `https://bedrock-runtime.REGION.amazonaws.com/openai/v1` or
`https://bedrock-mantle.REGION.api.aws/v1` with your region. Choose a model
that supports streaming Chat Completions on that endpoint. This preset
uses a Bedrock bearer key. It doesn't support AWS SigV4 signing.

The presets check the URL format. Verify your own resource and region
before supplying a key. For a different compatible gateway use `custom`.

## Renew a credential

For expiring credentials, pass an async function as `key`. Ai calls
it with `false` for the first request. After an HTTP 401, Ai calls it
with `true` and tries once more. In Go, set `KeyFunc` instead of `Key`. It also
receives the request's context. In Rust, pass `Key::supply` an async closure. Return the refreshed key or throw. If
a service rotates refresh tokens, serialize renewal per account and
persist the replacement before handing it to another request.

## Control where requests go

Select trusted endpoints in application code. If you use a URL from a user or
[catalog entry](catalog.md), you may send credentials and prompts to the
wrong host. Use HTTPS for remote providers. Ai rejects redirects. If
you supply a custom `fetch`, enforce the same redirect policy and honor
the request's abort signal. In Go, `HTTPClient` replaces the default client. Ai
still refuses redirects, and its transport must honor cancellation. In Rust,
`transport` takes anything that implements `ai::http::Transport`. It must not
follow redirects, and dropping its future or the response body must stop the
transfer.
