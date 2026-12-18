# Stream a reply

Use `ai.stream()` when you want to display a reply as it arrives and
inspect the outcome at the end. For an offline demo, run
`bun test/consumer/stream.ts` in the [example checkout](first.md#run-the-example).
It retries one 503, then prints `Preview port 4173`. To try follow-ups
and cancellation with a local model, run the [chat example](../examples/README.md#chat-with-memory).

## Display the text

Save this as `stream.mts` in a project using the current source build.
Set the [OpenAI environment variables](first.md#stream-a-live-reply).
Run `bun stream.mts` or `node stream.mts`. Each attempt may incur charges.

```ts
import { connect } from "@arocomputer/ai"

const ai = connect({
  provider: "openai",
  model: process.env.MODEL!,
  apiKey: process.env.OPENAI_API_KEY!,
  timeout: 30_000,
  firstByteTimeout: 10_000,
  idleTimeout: 5_000,
  retries: 1,
})

for await (const event of ai.stream({
  messages: [{ role: "user", text: "Port 4173 busy. Listening on 4174. Which port do I open?" }],
  onRetry: ({ attempt, delayMs }) => console.error("Retry after attempt", attempt, "in", delayMs, "ms"),
})) {
  if (event.type === "text") {
    process.stdout.write(event.text)
    continue
  }
  const turn = event.response
  if (turn.outcome !== "text") throw new Error(turn.stopReason ?? turn.outcome)
  console.log()
  if (turn.usageKnown) console.log(turn.usage)
}
```

You should see a reply mentioning `4174`. The iterator starts on the first
read. Each `text` event adds a fragment. A slow consumer can receive several
fragments together. The final `done` event carries the same response as
`complete()`, including the assembled text. Printing it again would duplicate
the answer.

## Handle an interruption

Text is provisional. The iterator can throw after yielding text, in which
case there is no `done` event. Mark that reply incomplete. Once text reaches
the iterator, Ai will never automatically replay that request.

A `done` event means the provider finished the exchange. Check the
[outcome](usage.md#read-the-outcome) before storing the reply or processing
[tool calls](tools.md). A tool-only turn can finish without text.
A refusal or output limit can also end the exchange.

## Stop a stream

Use `break` to cancel a running stream from inside the loop. To cancel
while waiting for the first event or the next fragment, pass an
`AbortController` signal and call `abort()` from your stop handler.
You can also [set timeouts](limits.md#set-a-deadline). For an existing
callback-based UI, `complete({ messages, onText })` still works.
