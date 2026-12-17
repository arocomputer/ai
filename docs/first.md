# Your first turn

Start with a repeatable answer, then try a live model. Both examples use
`connect` to choose a provider and `complete` to ask for one response.

## Run the example

Use a fresh checkout of Ai for this step. You'll need Git, Bun and network
access to download the source and development tools. The example itself
runs offline and needs no API key.

```sh
git clone https://github.com/arocomputer/ai.git
cd ai
bun install --frozen-lockfile --ignore-scripts
bun run build
bun examples/tools.ts
```

You should see one line.

```text
Preview port 4173
```

Open [tools.ts](../examples/tools.ts). The `fetch` function supplies a
scripted provider response. On the first turn the model asks for
`preview_port`. The app checks the request and returns the string `"4173"`.
On the next turn the scripted provider echoes that result.

Change `output: "4173"` to `output: "4174"` in your local copy and rerun
`bun examples/tools.ts`. The answer changes to `Preview port 4174`. The app
supplies the fact that changes the answer.

## Stream a live reply

Back in [your own project](install.md), save the following as `preview.mts`.
This time the app has a log, so one turn is enough. Set `MODEL` to an OpenAI
model ID available to your account and `OPENAI_API_KEY` to your API key in
the process environment. This request can incur charges.

```ts
import { connect } from "@arocomputer/ai"

const model = process.env.MODEL
const apiKey = process.env.OPENAI_API_KEY
if (!model || !apiKey) throw new Error("Set MODEL and OPENAI_API_KEY")

const ai = connect({ provider: "openai", model, apiKey })
const turn = await ai.complete({
  instructions: "Explain the log in one sentence. Include the URL.",
  messages: [{
    role: "user",
    text: "Port 4173 in use. Listening at http://localhost:4174",
  }],
  signal: AbortSignal.timeout(30_000),
  onText: (delta) => process.stdout.write(delta),
})

console.log()
if (turn.outcome !== "text") throw new Error(turn.stopReason ?? turn.outcome)
if (turn.usageKnown) console.log(turn.usage)
```

Run `bun preview.mts` or `node preview.mts`. Expect an explanation like
“Port 4173 was busy, so your preview is running at `http://localhost:4174`.”
The wording and token counts depend on your model.

## Read the result

`onText` receives each new fragment. Once `complete` resolves,
`turn.message.text` contains the assembled reply. Printing both would show
the answer twice. A stream can fail after the first words arrive, so use
the fragments for display and check the [outcome](usage.md#read-the-outcome)
before acting on a reply.

Try a [different provider](providers.md) or let your app
[answer a tool call](tools.md) when the log is missing.
