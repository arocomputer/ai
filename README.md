<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/brand/ai-light.svg">
    <img src=".github/brand/ai-dark.svg" width="96" alt="Ai">
  </picture>
</p>

<p align="center"><strong>One turn at a time.</strong></p>

<p align="center">
  <a href="docs/usage.md">Guide</a> ·
  <a href="examples/README.md">Examples</a> ·
  <a href="https://www.npmjs.com/package/@arocomputer/ai">npm</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

Ai is a TypeScript client for OpenAI, Anthropic and compatible APIs. Stream
text as it arrives, get proposed tool calls when the turn finishes, or parse
a typed answer. Your app decides what to run and when to ask again.

Runs on Bun and Node.js 24+ with zero runtime dependencies.

## Install

```sh
bun add @arocomputer/ai
# or
npm install @arocomputer/ai
```

## Stream a turn

Set `MODEL` and `OPENAI_API_KEY` in your environment. This example makes one
billable request. To try Ai without a key, run the [offline demo](#try-it-offline).

```ts
import { connect } from "@arocomputer/ai"

const ai = connect({
  provider: "openai",
  model: process.env.MODEL!,
  apiKey: process.env.OPENAI_API_KEY!,
})

const turn = await ai.complete({
  messages: [{ role: "user", text: "What is a merge base?" }],
  signal: AbortSignal.timeout(30_000),
  onText: (text) => process.stdout.write(text),
})

if (turn.incomplete) throw new Error(turn.incomplete)
```

For Anthropic, change `provider` to `"anthropic"` and supply a Claude model
and its API key. For a local server, use a [custom endpoint](docs/usage.md#providers).

## What comes back

| Outcome | What your app can do |
| --- | --- |
| `text` | Read the final answer from `turn.message.text`. |
| `tools` | Check permissions and arguments, then send the [tool results](docs/usage.md#tools) in the next turn. |
| `refused`, `paused`, `truncated` | Inspect `turn.stopReason` and decide whether to continue. These turns expose no calls. |

A broken stream or invalid tool batch rejects the turn. Use streamed text
for display and wait for the completed turn before acting on a proposal.

## Try it offline

From a checkout, run a two-turn example that looks up a preview port.
The provider replies are scripted.

```sh
bun install --frozen-lockfile --ignore-scripts
npm run build
node examples/tools.ts
# Preview port 4173
```

Explore [structured answers](examples/structured.ts), [retries](examples/retry.ts)
and [model discovery](examples/catalog.ts), or read the [full guide](docs/usage.md).

## Project

[Roadmap](ROADMAP.md) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) ·
[Brand assets](.github/brand/guide.md) · [Apache-2.0](LICENSE) · [Notices](NOTICE)
