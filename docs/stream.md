# Stream a reply

Use `ai.stream()` to display a reply as it arrives and inspect the
outcome at the end. For an offline demo, run
`bun test/consumer/stream.ts` in the [example checkout](first.md#run-the-example).
It retries one 503, then prints `Preview port 4173`. To try follow-ups
and cancellation with a local model, run the [chat example](../examples/README.md#chat-with-memory).

## Display the text

Save this as `stream.mts` in a project using the current source build.
Set the [OpenAI environment variables](first.md#stream-a-live-reply).
Run `bun stream.mts` or `node stream.mts`. Each attempt may incur charges.

```ts
import { connect, user } from "@arocomputer/ai"

const ai = connect(`openai/${process.env.MODEL}`, {
  key: process.env.OPENAI_API_KEY!,
  timeout: { total: 30_000, first: 10_000, idle: 5_000 },
  retries: 1,
})

for await (const event of ai.stream({
  messages: [user("Port 4173 busy. Listening on 4174. Which port do I open?")],
  onRetry: ({ attempt, wait }) => console.error("Retry after attempt", attempt, "in", wait, "ms"),
})) {
  if (event.type === "text") {
    process.stdout.write(event.text)
    continue
  }
  const { outcome, usage } = event.reply
  if (outcome !== "text") throw new Error(outcome)
  console.log()
  if (usage) console.log(usage)
}
```

You should see a reply mentioning `4174`. The iterator starts on the first
read. Each `text` event adds a fragment. A slow consumer can receive several
fragments together. The final `done` event carries the same reply as
`generate()`, including the assembled text. Printing it again would duplicate
the answer.

## Handle an interruption

Text is provisional. If the iterator throws after yielding text, there's
no `done` event. Mark that reply incomplete. Once the iterator receives
text, Ai never retries that request automatically.

A `done` event means the provider finished the exchange. Check the
[outcome](usage.md#read-the-outcome) before storing the reply or processing
[tool calls](tools.md). A tool-only turn can finish without text.
A refusal or output limit can also end the exchange.

## Stop a stream

Use `break` to cancel a running stream from inside the loop. To cancel
while waiting for the first event or the next fragment, pass an
`AbortController` signal and call `abort()` from your stop handler.
You can also [set timeouts](limits.md#set-a-deadline).
