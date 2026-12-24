# Package checks

Each client has a small application here that imports it the way a consumer
does. The checks build each one against the packed client, outside the
repository, so run them with `./x verify`, `./x go` and `./x rust`.

## TypeScript

`./x verify` runs these against a freshly packed tarball, under Node and Bun.

| Application | What to look for | Output |
| --- | --- | --- |
| [stream.ts](ts/stream.ts) | Print text after one retry, then check the reply | `Retrying after 503` then `Preview port 4173` |
| [tools.ts](ts/tools.ts) | Validate one proposed call, append its result with the same call ID, then finish | `Preview port 4173` |
| [structured.ts](ts/structured.ts) | Parse a JSON answer and check the port range locally | `4173` |
| [catalog.ts](ts/catalog.ts) | Resolve a nested model ID from a models.dev snapshot and check context and tool support | `org/small responses 8192` |
| [retry.ts](ts/retry.ts) | Recover from a single HTTP 503 within a deadline | `Ready 2` |

## Go

[The Go consumer](go/main.go) imports the native client from a separate
module and runs one offline tool turn. `./x go` builds and runs it after
the Go tests and expects `tools port preview 12`.

## Rust

[The Rust consumer](rust/main.rs) imports the native client from a separate
crate and runs one offline tool turn. `./x rust` builds it against the
packaged crate after the Rust tests and expects `tools port preview 12`.
