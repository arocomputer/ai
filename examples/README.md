# Ai examples

From the repository root, install the development tools and build the package
once. The examples import the same public entry points available to consumers.

```sh
bun install --frozen-lockfile --ignore-scripts
npm run build
node examples/tools.ts
```

Use Node.js 24+ or substitute `bun` for `node`. The offline examples use
synthetic provider events. They work without credentials or an internet connection.

## Offline

| Run from the root | What to look for | Output |
| --- | --- | --- |
| [`node examples/stream.ts`](stream.ts) | Iterate over text after one retry and check the final event | `Retrying after 503` then `Preview port 4173` |
| [`node examples/tools.ts`](tools.ts) | Validate one proposed call, append its result with the same call ID, then finish | `Preview port 4173` |
| [`node examples/structured.ts`](structured.ts) | Parse a JSON answer and check the port range locally | `4173` |
| [`node examples/catalog.ts`](catalog.ts) | Resolve a nested model ID from a models.dev snapshot and check context and tool support | `org/small responses 8192` |
| [`node examples/retry.ts`](retry.ts) | Recover from a single HTTP 503 within a deadline | `Ready 2` |
| [`echo hello \| node examples/bridge/turn.ts`](bridge/turn.ts) | Pass a prompt on stdin and return a complete answer on stdout | `Offline echo hello` |

Use `npm run verify` to repeat these examples against a freshly packed tarball.

## Rust and Go

[The Rust caller](bridge/main.rs) and [the Go caller](bridge/main.go) send a
prompt to the same TypeScript program over a pipe. Both use only their language's
standard library. Install Node.js 24+ on PATH. Run from a trusted checkout.

```sh
go run examples/bridge/main.go
out=$(mktemp -d)
rustc --edition=2021 examples/bridge/main.rs -o "$out/ai"
"$out/ai"
```

Both print `Offline echo What is a merge base?`. Run `npm run bridge` to build
and check both in a temporary directory. Each invocation starts a Node process.
Use this for a short CLI task where one final text answer is enough. Errors go
to stderr and a nonzero exit status means the caller should discard stdout.

For a **billable OpenAI request**, export `MODEL` and `OPENAI_API_KEY` and pass
`--live` to either caller. The adapter reads credentials from the child
environment only in live mode. The prompt stays off the command line.
This example assumes small, trusted inputs. It provides no native SDK, tool
execution, incremental output or long-lived process management.

## Real endpoints

These scripts make requests when you run them. Hosted requests can
incur charges. Choose a model available to your account and set variables
outside the source tree. Never commit keys.

| Example | Required environment | Behavior |
| --- | --- | --- |
| [`node examples/turn.ts`](turn.ts) | `OPENAI_API_KEY`, `MODEL` | Streams Responses text once and writes usage to stderr |
| [`node examples/anthropic.ts`](anthropic.ts) | `ANTHROPIC_API_KEY`, `MODEL` | Requests a short Messages reply with a deadline and output budget |
| [`node examples/plans.ts`](plans.ts) | `OPENCODE_API_KEY` | Reads OpenCode Go usage without a model request |
| [`node examples/openrouter.ts`](openrouter.ts) | `MODEL` | Authorizes a user-owned key and sends one billable request. Revoke the key in OpenRouter after the demo. |
| [`node examples/local.ts`](local.ts) | `MODEL` | Calls an existing Chat Completions server at `127.0.0.1:11434/v1` without a key |
