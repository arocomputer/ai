# Get your first reply

Find out which port a preview server is using.

- **Without a key**, [run the example](#run-the-example) in a copy of the Ai repository. A scripted model asks your app for the port.
- **With an OpenAI key**, [stream a live reply](#stream-a-live-reply) in your own project. The model reads the port from a log.

## Run the example

Run these commands outside your app's directory. You need Git, Bun and an
internet connection for setup. Once built, the example runs offline without
an API key.

```sh
git clone https://github.com/arocomputer/ai.git
cd ai
bun install --frozen-lockfile --ignore-scripts
bun run build
bun test/consumer/tools.ts
```

You should see one line.

```text
Preview port 4173
```

Open [tools.ts](../test/consumer/tools.ts). The `fetch` function supplies a
scripted provider response. On the first turn the model asks for
`preview_port`. The app checks the request and returns the string `"4173"`.
On the next turn the scripted provider echoes that result.

Change `answer(call, "4173")` to `answer(call, "4174")` in your local copy and rerun
`bun test/consumer/tools.ts`. The answer changes to `Preview port 4174` because
the app supplies the port. See [how to answer a tool call](tools.md) to
use this pattern with a live model.

## Stream a live reply

[Install Ai](install.md) in your project and save this code as `preview.mts`.
Set `MODEL` to an OpenAI model ID available to your account and
`OPENAI_API_KEY` to your API key in the process environment. This request
can incur charges. For Claude, [replace the connection setup](providers.md#openai-and-anthropic)
before running the file.

```ts
import { connect, user } from "@arocomputer/ai"

const model = process.env.MODEL
const key = process.env.OPENAI_API_KEY
if (!model || !key) throw new Error("Set MODEL and OPENAI_API_KEY")

const ai = connect(`openai/${model}`, { key })
for await (const event of ai.stream({
  instructions: "Explain the log in one sentence. Include the URL.",
  messages: [user("Port 4173 in use. Listening at http://localhost:4174")],
  signal: AbortSignal.timeout(30_000),
})) {
  if (event.type === "text") process.stdout.write(event.text)
  else {
    console.log()
    if (event.reply.outcome !== "text") throw new Error(event.reply.outcome)
    if (event.reply.usage) console.log(event.reply.usage)
  }
}
```

Run `bun preview.mts` or `node preview.mts`. Expect an explanation like
"Port 4173 was busy, so your preview is running at `http://localhost:4174`."
The wording and token counts depend on your model.

## Read the result

Each `text` event carries a new fragment. The last event carries the reply,
and `event.reply.text` is the whole text. Printing both would show
the answer twice. A stream can fail after the first words arrive, so use
the fragments for display and check the [outcome](usage.md#read-the-outcome)
before acting on a reply.

To handle interruptions and a Stop button, see [Stream a reply](stream.md).
If you don't need live text, `await ai.generate(...)` returns the same reply.
To explain why the port changed, [ask a follow-up](usage.md). To use the
port in your UI, [extract a number from the log](structured.md).
