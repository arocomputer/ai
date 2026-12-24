# Package checks

From the repository root, install the development tools and build the package
once. The examples import the same public entry points available to consumers.

```sh
bun install --frozen-lockfile --ignore-scripts
bun run build
node test/consumer/ts/tools.ts
```

Use Node.js 24+ or substitute `bun` for `node`. The offline examples use
synthetic provider events and need no credentials or internet connection.

## Offline

| Run from the root | What to look for | Output |
| --- | --- | --- |
| [`node test/consumer/ts/stream.ts`](ts/stream.ts) | Print text after one retry, then check the reply | `Retrying after 503` then `Preview port 4173` |
| [`node test/consumer/ts/tools.ts`](ts/tools.ts) | Validate one proposed call, append its result with the same call ID, then finish | `Preview port 4173` |
| [`node test/consumer/ts/structured.ts`](ts/structured.ts) | Parse a JSON answer and check the port range locally | `4173` |
| [`node test/consumer/ts/catalog.ts`](ts/catalog.ts) | Resolve a nested model ID from a models.dev snapshot and check context and tool support | `org/small responses 8192` |
| [`node test/consumer/ts/retry.ts`](ts/retry.ts) | Recover from a single HTTP 503 within a deadline | `Ready 2` |

Use `bun run verify` to repeat these examples against a freshly packed tarball.

## Go

[The Go consumer](go/main.go) imports the native client from a separate
module and runs one offline tool turn. `bun run go` builds and runs it after
the Go tests and expects `tools port preview 12`.

## Rust

[The Rust consumer](rust/main.rs) imports the native client from a separate
crate and runs one offline tool turn. `bun run rust` builds it against the
packaged crate after the Rust tests and expects `tools port preview 12`.
