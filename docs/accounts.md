# Connect an account

Choose the connection that matches how the user pays. Let each user
authorize their own account. Keep credentials local to the application,
separate from prompts, transcripts and logs.

| Account | How to connect | What covers the request |
| --- | --- | --- |
| ChatGPT | [Sign in from an eligible app](chatgpt.md) | Eligible plan access under OpenAI's requirements |
| OpenCode Go | [Use the subscriber's key](#use-opencode-go) | Go limits for coding agents, with optional paid overage |
| Ollama Cloud | [Use an Ollama key](#use-ollama-cloud) | Included or purchased usage credits |
| OpenRouter | [Authorize an API key](#sign-in-with-openrouter) | The user's OpenRouter credits |

## Use OpenCode Go

OpenCode Go is a subscription and has nothing to do with the Go language.
[It supports other coding agents](https://opencode.ai/docs/go/) that
send typical coding requests. Use your own app name and version for
`app`. Generate an opaque `session` ID once per conversation and
reuse it across turns. Ai sends it as `x-opencode-session`. Choose the
bare ID of an available text model. The preset defaults to Chat Completions.
For [other supported routes](https://opencode.ai/docs/console/harnesses/#base-urls),
pass `protocol: "responses"` or `protocol: "anthropic"`. Ai uses the Go
endpoint for the selected protocol.

```ts
import { connect, user } from "@arocomputer/ai"
import * as opencode from "@arocomputer/ai/opencode"

const key = process.env.OPENCODE_API_KEY
if (!key) throw new Error("Set OPENCODE_API_KEY or supply a credential function")
const ai = connect(`opencode-go/${process.env.MODEL}`, {
  key,
  app: "preview-reviewer/1.0",
  timeout: 30_000,
})

const { rolling, weekly, monthly } = await opencode.usage(key)
if ([rolling, weekly, monthly].some(m => m.status === "rate-limited"))
  throw new Error("Check Go usage before continuing")

const session = crypto.randomUUID()
const reply = await ai.generate({
  session,
  messages: [user("Explain why JSON.stringify({ port: undefined }) drops the port.")],
})
if (reply.outcome === "text") console.log(reply.text)
```

```go
package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"os"
	"time"

	"aro.computer/ai"
	"aro.computer/ai/opencode"
)

func main() {
	key := os.Getenv("OPENCODE_API_KEY")
	client, err := ai.Connect("opencode-go/"+os.Getenv("MODEL"), ai.Options{
		Key:     key,
		App:     "preview-reviewer/1.0",
		Timeout: ai.Timeout{Total: 30 * time.Second},
	})
	if err != nil {
		log.Fatal(err)
	}

	ctx := context.Background()
	usage, err := opencode.Usage(ctx, opencode.Account{Key: key})
	if err != nil {
		log.Fatal(err)
	}
	for _, meter := range []opencode.Meter{usage.Rolling, usage.Weekly, usage.Monthly} {
		if meter.Status == "rate-limited" {
			log.Fatal("Check Go usage before continuing")
		}
	}

	reply, err := client.Generate(ctx, ai.Turn{
		Session:  rand.Text(),
		Messages: []ai.Message{ai.User("Explain why JSON.stringify({ port: undefined }) drops the port.")},
	})
	if err != nil {
		log.Fatal(err)
	}
	if reply.Outcome == ai.OutcomeText {
		fmt.Println(reply.Text)
	}
}
```

```rs
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use ai::providers::opencode::usage;
use ai::{Options, Outcome, Timeout, Turn, connect, user};

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let key = std::env::var("OPENCODE_API_KEY")?;
    let options = Options {
        key: key.as_str().into(),
        app: "preview-reviewer/1.0".into(),
        timeout: Timeout::total(Duration::from_secs(30)),
        ..Default::default()
    };
    let client = connect(&format!("opencode-go/{}", std::env::var("MODEL")?), options)?;

    let windows = usage(key.into(), None).await?;
    for meter in [&windows.rolling, &windows.weekly, &windows.monthly] {
        if meter.status == "rate-limited" {
            return Err("Check Go usage before continuing".into());
        }
    }

    // Any opaque ID works. Generate it once per conversation.
    let session = format!(
        "preview-{}",
        SystemTime::now().duration_since(UNIX_EPOCH)?.as_nanos()
    );
    let turn = Turn {
        session,
        ..Turn::new([user(
            "Explain why JSON.stringify({ port: undefined }) drops the port.",
        )])
    };
    let reply = client.generate(turn).await?;
    if reply.outcome == Outcome::Text {
        println!("{}", reply.text);
    }
    Ok(())
}
```

## Reuse a saved key

Supply the same [credential function](providers.md#renew-a-credential)
to `connect` and `opencode.usage`. Ai calls it with `false` for the first
attempt and once with `true` after a 401. Your application decides where
to read the key and how to rotate it. An empty or malformed Go key fails
before Ai sends the prompt.

The [plan example](../ts/examples/plans.ts) reads `OPENCODE_API_KEY` by default.
To use a file saved by `diffuse auth login` for the Go preset, run this
from a trusted Ai checkout after building it.

```sh
node ts/examples/plans.ts --auth-file "$HOME/.diffuse/auth.json"
```

The example selects only the `opencode-go` entry, formatted as
`{"opencode-go":{"api_key":"…"}}`. It also accepts Diffuse's older
`{"type":"api","key":"…"}` entries. The example rejects accounts with
extra fields such as a custom base URL to avoid sending a key to the wrong
host.

To reuse the [key supplier](../ts/examples/key.ts) in your application, call
`keyFile(path, provider)` with the matching provider ID. A missing entry
stops the request, even if another account is available. The process can
read the whole file, so share it only with applications you trust.

Adjust the path if you set `DIFFUSE_HOME`. Only give the example a trusted
absolute path. The [file reader](../ts/examples/key.ts) checks ownership and
permissions on macOS and Linux. The file is unencrypted. Ai itself never
searches your home directory or imports another application's credentials.

The example sends the key only to the Go usage endpoint. It exits with
code 2 if any window is rate-limited. The meter is a snapshot.
If the workspace enables balance spending, requests can still incur costs.
Review the workspace's privacy settings and [terms](https://opencode.ai/legal/terms-of-service/)
before sending code. Never redistribute a key or resell account access.

## Use Ollama Cloud

Connect to `ollama-cloud/MODEL` with an [Ollama API key](https://docs.ollama.com/cloud)
and a cloud model ID. The [cloud endpoint](https://docs.ollama.com/openai)
is separate from the local `ollama` preset. Check [plan credits and
billing](https://ollama.com/pricing) before enabling automatic retries.
A local Ollama server can also forward cloud model requests. Choose a
locally installed model when your application must stay offline.

## Sign in with OpenRouter

[OpenRouter's PKCE flow](https://openrouter.ai/docs/use-cases/oauth-pkce)
creates a user-controlled API key. In a terminal, run
[openrouter.ts](../ts/examples/openrouter.ts) with `MODEL` set. Open the
printed link and enter the single-use authorization code. The example
makes one billable request and keeps the key in memory. Revoke the key
in OpenRouter after the demo.

For a browser callback, create one attempt per user session. Open
`attempt.url` in the browser and pass the complete returned URL to
`finish` on the same attempt.

```ts
import { connect } from "@arocomputer/ai"
import * as openrouter from "@arocomputer/ai/openrouter"

export async function authorize(
  redirect: (url: string) => Promise<string>,
  model: string,
) {
  const attempt = openrouter.begin({
    callbackURL: "https://example.com/auth/openrouter",
    label: "Preview",
  })
  const key = await attempt.finish(await redirect(attempt.url))
  return connect(`openrouter/${model}`, { key })
}
```

```go
package preview

import (
	"context"

	"aro.computer/ai"
	"aro.computer/ai/openrouter"
)

// Authorize opens the sign-in page with redirect, which returns the address the
// browser came back to.
func Authorize(ctx context.Context, redirect func(url string) (string, error), model string) (*ai.Client, error) {
	attempt, err := openrouter.Begin(openrouter.Options{
		CallbackURL: "https://example.com/auth/openrouter",
		Label:       "Preview",
	})
	if err != nil {
		return nil, err
	}
	address, err := redirect(attempt.URL)
	if err != nil {
		return nil, err
	}
	key, err := attempt.Finish(ctx, address)
	if err != nil {
		return nil, err
	}
	return ai.Connect("openrouter/"+model, ai.Options{Key: key})
}
```

```rs
use std::error::Error;

use ai::providers::openrouter::{self, begin};
use ai::{Client, Options, connect};

/// Opens the sign-in page with `redirect`, which returns the address the
/// browser came back to.
pub async fn authorize<F>(redirect: F, model: &str) -> Result<Client, Box<dyn Error>>
where
    F: AsyncFnOnce(&str) -> Result<String, Box<dyn Error>>,
{
    let attempt = begin(openrouter::Options {
        callback_url: "https://example.com/auth/openrouter".into(),
        label: "Preview".into(),
        ..Default::default()
    })?;
    let address = redirect(&attempt.url).await?;
    let key = attempt.finish(&address).await?;
    Ok(connect(
        &format!("openrouter/{model}"),
        Options {
            key: key.into(),
            ..Default::default()
        },
    )?)
}
```

Use your own HTTPS callback or an HTTP localhost listener. Ai checks the
callback origin, path and state before exchanging the code. Start a fresh
attempt if the exchange fails. In Rust, the sign-in needs the `openrouter` feature. Your application owns the callback server,
browser launch, cancellation and secure storage of the issued key.

## Check a key before saving it

In Go, `credentials.Verify(ctx, provider, key)` from `aro.computer/ai/credentials`
checks a key without sending a prompt. In Rust, it's
`ai::credentials::verify(provider, key)`. The TypeScript client has no equivalent yet.
It sends HTTPS GET requests to fixed addresses, refuses redirects and stops after
15 seconds or your context's earlier deadline.

| Provider | What it checks |
| --- | --- |
| `openai`, `anthropic`, `google`, `deepseek`, `xai`, `mistral` | The model list refuses an anonymous request, then accepts the key |
| `openrouter` | The key's usage |
| `opencode-go` | The rolling, weekly and monthly usage windows. A spent limit is an error. |

Use `errors.Is(err, credentials.ErrRejected)` to offer another try after a 401.
`credentials.ErrUnsupported` means the key is unverified, and a restricted key may
not be allowed to list models. In Rust, these are `VerifyError::Rejected` and
`VerifyError::Unsupported`. Success confirms only the checked operation, not
model access, billing or tool support.

## Gemini and Claude

Use a [Gemini Developer API key](https://ai.google.dev/gemini-api/docs/openai)
with `google`. Google's [Gemini CLI terms](https://geminicli.com/docs/resources/tos-privacy/)
explicitly prohibit third-party access through Gemini CLI OAuth. A Google AI
subscription alone does not authorize this integration.

Use an API key with `anthropic`. [Anthropic's terms for Claude Code](https://code.claude.com/docs/en/legal-and-compliance)
prohibit offering Claude.ai login in third-party applications. Ai leaves
Claude Code and Gemini CLI credentials untouched.
