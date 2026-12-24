# Package checks

From the repository root, install the development tools and build the package
once. The examples import the same public entry points available to consumers.

```sh
bun install --frozen-lockfile --ignore-scripts
bun run build
node test/consumer/tools.ts
```

Use Node.js 24+ or substitute `bun` for `node`. The offline examples use
synthetic provider events and need no credentials or internet connection.

## Offline

| Run from the root | What to look for | Output |
| --- | --- | --- |
| [`node test/consumer/stream.ts`](stream.ts) | Print text after one retry, then check the reply | `Retrying after 503` then `Preview port 4173` |
| [`node test/consumer/tools.ts`](tools.ts) | Validate one proposed call, append its result with the same call ID, then finish | `Preview port 4173` |
| [`node test/consumer/structured.ts`](structured.ts) | Parse a JSON answer and check the port range locally | `4173` |
| [`node test/consumer/catalog.ts`](catalog.ts) | Resolve a nested model ID from a models.dev snapshot and check context and tool support | `org/small responses 8192` |
| [`node test/consumer/retry.ts`](retry.ts) | Recover from a single HTTP 503 within a deadline | `Ready 2` |
| [`echo hello \| node test/consumer/bridge/turn.ts`](bridge/turn.ts) | Pass a prompt on stdin and return a complete answer on stdout | `Offline echo hello` |

Use `bun run verify` to repeat these examples against a freshly packed tarball.

## Go

[The Go consumer](go/main.go) imports the native client from a separate
module and runs one offline tool turn. `bun run go` builds and runs it after
the Go tests and expects `tools port preview 12`.

## Rust

[The Rust consumer](rust/main.rs) imports the native client from a separate
crate and runs one offline tool turn. `bun run rust` builds it against the
packaged crate after the Rust tests and expects `tools port preview 12`.

## Bridge

[The Rust caller](bridge/main.rs) sends a prompt to the same TypeScript program
over a pipe, using only the standard library. Go and Rust have native clients
([Go](../../go/README.md), [Rust](../../rust/README.md)) and need no bridge. Install Node.js 24+ on PATH. Run from a trusted checkout.

```sh
out=$(mktemp -d)
rustc --edition=2021 test/consumer/bridge/main.rs -o "$out/ai"
"$out/ai"
```

It prints `Offline echo What is a merge base?`. Run `bun run bridge` to build
and check it in a temporary directory. Each invocation starts a Node process.
Use this for a short CLI task where one final text answer is enough. Errors go
to stderr and a nonzero exit status means the caller should discard stdout.

For a **billable OpenAI request**, export `MODEL` and `OPENAI_API_KEY` and pass
`--live` to the caller. The adapter reads credentials from the child
environment only in live mode. The prompt stays off the command line.
This example assumes small, trusted inputs. It provides no native SDK, tool
execution, incremental output or long-lived process management.
