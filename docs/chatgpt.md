# Add ChatGPT sign-in

Let users of an eligible local open-source app connect their ChatGPT
plan. Check [OpenAI’s eligibility and token sharing requirements](https://developers.openai.com/siwc/token-sharing-open-source)
first. If you have an API key, [connect to OpenAI](providers.md#openai-and-anthropic)
directly.

The two helpers below belong in separate modules. Call `signIn` when a
user connects an account. Pass the returned account and a model ID to
`forAccount` to get a client.

## Start a local sign-in

Import the helpers from `@arocomputer/ai/chatgpt`. In Go, the
[chatgpt package](../go/README.md#connect-an-account) follows the same
steps. Your application supplies its display name, a persistent opaque ID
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

`begin` opens a temporary loopback listener. The browser returns to
`127.0.0.1` after approval. If your app offers a manual fallback, pass
the complete callback address to `finish` on the same attempt. Keep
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

Use an app-specific tool namespace. ChatGPT requires the public Responses
endpoint and sets its own output limit, so leave out `maxTokens`.
Keep tokens within the application that obtained them.

## Refresh and sign out

Check `expires_at` in milliseconds. Serialize `refresh(account)` calls
per account. Persist the returned account, including the rotated refresh
token, before releasing the lock. Rebuild a client that captured a static
access token or use a [credential function](providers.md#renew-a-credential).
If OpenAI refuses, `refresh` throws a `ProviderError` whose `code`, such as
`invalid_grant`, gives the reason. Its message is safe to log, but `detail` isn't.

On sign-out call `revoke(account)`. A `false` result means the service
couldn't confirm revocation. Clear local credentials even if revocation
fails. Keep registration details separate from tokens.
