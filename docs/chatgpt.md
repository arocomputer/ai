# Add ChatGPT sign-in

Let users of an eligible local open-source app connect their ChatGPT
plan. Check [OpenAI's eligibility and token sharing requirements](https://developers.openai.com/siwc/token-sharing-open-source)
first. If you have an API key, [connect to OpenAI](providers.md#openai-and-anthropic)
directly.

The two helpers below belong in separate modules. Call `signIn` when a
user connects an account. Pass the returned account and a model ID to
`forAccount` to get a client.

## Start a local sign-in

Import the helpers from `@arocomputer/ai/chatgpt`, `aro.computer/ai/chatgpt` in
Go or `ai::providers::chatgpt` in Rust, where they need the `chatgpt` feature. Your application supplies its display name, a persistent opaque ID
for this installation and a way to open the system browser. Pass the
previous account when the same user signs in again.

```ts
import * as chatgpt from "@arocomputer/ai/chatgpt"

export async function signIn(
  hostId: string,
  openBrowser: (url: string) => Promise<void>,
  previous?: chatgpt.Account,
) {
  const attempt = await chatgpt.begin({ app: "Preview", hostId, previous })
  try {
    await openBrowser(attempt.url)
    const address = await attempt.callback
    return await attempt.finish(address)
  } finally {
    attempt.close()
  }
}
```

```go
package preview

import (
	"context"

	"aro.computer/ai/chatgpt"
)

func SignIn(ctx context.Context, hostID string, openBrowser func(url string) error, previous *chatgpt.Account) (chatgpt.Account, error) {
	attempt, err := chatgpt.Begin(chatgpt.Options{App: "Preview", HostID: hostID, Previous: previous})
	if err != nil {
		return chatgpt.Account{}, err
	}
	defer attempt.Close()
	if err := openBrowser(attempt.URL); err != nil {
		return chatgpt.Account{}, err
	}
	select {
	case address := <-attempt.Callback:
		return attempt.Finish(ctx, address)
	case <-ctx.Done():
		return chatgpt.Account{}, ctx.Err()
	}
}
```

```rs
use std::error::Error;

use ai::providers::chatgpt::{Account, Options, begin};

pub async fn sign_in(
    host_id: &str,
    open_browser: impl FnOnce(&str) -> std::io::Result<()>,
    previous: Option<Account>,
) -> Result<Account, Box<dyn Error>> {
    let options = Options {
        app: "Preview".into(),
        host_id: host_id.into(),
        previous,
        ..Default::default()
    };
    let attempt = begin(options).await?;
    open_browser(&attempt.url)?;
    let address = attempt.callback().await?;
    Ok(attempt.finish(&address).await?)
}
```

`begin` opens a temporary loopback listener. The browser returns to
`127.0.0.1` after approval. If your app offers a manual fallback, pass
the complete callback address to `finish` on the same attempt. In Go, a
`*chatgpt.CallbackError` means the attempt is still active and the user can correct
the address. In Rust, that is `Error::Callback`. The Rust listener answers the
browser only while `callback()` is awaited, and dropping the attempt closes it. Keep
both URLs private. Give users a way to cancel a pending sign-in and
close the listener when they leave.

## Connect the selected account

Store the returned account securely, scoped to its `client_id` and
`subject`. Ask `models` which model IDs this account can use. The example
checks the user's selection and creates a client for the current token.

```ts
import { connect } from "@arocomputer/ai"
import * as chatgpt from "@arocomputer/ai/chatgpt"

export async function forAccount(account: chatgpt.Account, model: string) {
  const key = account.access_token
  if (!key) throw new Error("Sign in to ChatGPT")
  const available = await chatgpt.models(key)
  if (!available.some((entry) => entry.slug === model))
    throw new Error("Choose a model available to this account")
  return connect(`chatgpt/${model}`, { key, namespace: "preview" })
}
```

```go
package preview

import (
	"context"
	"errors"
	"slices"

	"aro.computer/ai"
	"aro.computer/ai/chatgpt"
)

func ForAccount(ctx context.Context, account chatgpt.Account, model string) (*ai.Client, error) {
	key := account.AccessToken
	if key == "" {
		return nil, errors.New("sign in to ChatGPT")
	}
	available, err := chatgpt.Models(ctx, key)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(available, func(m chatgpt.Model) bool { return m.Slug == model }) {
		return nil, errors.New("choose a model available to this account")
	}
	return ai.Connect("chatgpt/"+model, ai.Options{Key: key, Namespace: "preview"})
}
```

```rs
use std::error::Error;

use ai::providers::chatgpt::{Account, models};
use ai::{Client, Options, connect};

pub async fn for_account(account: &Account, model: &str) -> Result<Client, Box<dyn Error>> {
    let key = account.access_token.as_str();
    if key.is_empty() {
        return Err("sign in to ChatGPT".into());
    }
    let available = models(key, None).await?;
    if !available.iter().any(|listed| listed.slug == model) {
        return Err("choose a model available to this account".into());
    }
    let options = Options {
        key: key.into(),
        namespace: "preview".into(),
        ..Default::default()
    };
    Ok(connect(&format!("chatgpt/{model}"), options)?)
}
```

Use an app-specific tool namespace. ChatGPT requires the public Responses
endpoint and sets its own output limit, so leave out `maxTokens`.
Keep tokens within the application that obtained them.

## Refresh and sign out

Check `expires_at`, in milliseconds since 1970. A saved account has the same JSON in
both languages. Serialize `refresh(account)` calls
per account. Persist the returned account, including the rotated refresh
token, before releasing the lock. Rebuild a client that captured a static
access token or use a [credential function](providers.md#renew-a-credential).
If OpenAI refuses, `refresh` fails with a `SignInError`, a `*chatgpt.Error` in Go or
`Error::Refused` in Rust, whose `code`, such as
`invalid_grant`, gives the reason. Its message is safe to log, but `detail` isn't.

On sign-out call `revoke(account)`. A `false` result means the service
couldn't confirm revocation. Clear local credentials even if revocation
fails. Keep registration details separate from tokens.

To send these requests through a proxy, pass your own `fetch`. In Go, pass a context
from `chatgpt.WithHTTPClient`. In Rust, set `transport` on the options and pass
it to `refresh`, `revoke` and `models`.
