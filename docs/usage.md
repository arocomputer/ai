# Conversations

Each call to `complete` sees the messages you send with that call. Your
application decides which turns to keep. This makes it possible to ask a
follow-up, branch from an earlier reply or start over with the same client.

## Ask a follow-up

Suppose the developer wants to know why the preview moved. Make two
requests using the [OpenAI setup](first.md#stream-a-live-reply). Both can
incur charges.

```ts
import { connect, type Message } from "@arocomputer/ai"

const ai = connect({
  provider: "openai",
  model: process.env.MODEL!,
  apiKey: process.env.OPENAI_API_KEY!,
})
const messages: Message[] = []

async function ask(text: string) {
  const user = { role: "user" as const, text }
  const turn = await ai.complete({
    messages: [...messages, user],
    signal: AbortSignal.timeout(30_000),
  })
  if (turn.outcome !== "text") throw new Error(turn.stopReason ?? turn.outcome)
  messages.push(user, turn.message)
  return turn.message.text
}

console.log(await ask("Port 4173 busy. Listening on 4174. Which port do I open?"))
console.log(await ask("Why did it change?"))
```

The second call includes the log, the first answer and the follow-up.
Only successful exchanges enter this history. Use separate histories for
different users. A `session` ID can help a gateway route requests. You
still need to send the messages.

## Read the outcome

Built-in clients report how a turn ended. Use `outcome` to choose the next
step and `stopReason` for the provider's explanation.

| Outcome | What to do |
| --- | --- |
| `text` | Read `message.text`. It can be empty. |
| `tools` | Review all proposed calls before [running a tool](tools.md). |
| `refused` | Show the refusal or ask the user to revise their request. |
| `paused` | Decide whether to resume the Anthropic Messages turn. |
| `truncated` | Inspect the stop reason. A shorter prompt or larger output budget may help. |

The last three outcomes set `incomplete` and expose no calls. A broken
stream, invalid batch or unsupported terminal state rejects the promise.
See [Troubleshooting](errors.md) for recovery steps.

## Preserve the assistant message

Append `turn.message` intact. Even a reply that looks like ordinary text
can include signed or encrypted provider data in `native`. Replay those
items only with their original protocol. When changing providers, start
a fresh history with the context you choose to share.

Long conversations use more input tokens on each request. If you shorten
history, keep a tool call and its results together. Check
[context limits](catalog.md#check-a-model) before sending a long transcript.
