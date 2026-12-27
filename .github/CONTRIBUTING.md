# Contributing to Ai

Ai is three clients in one repository: TypeScript in `ts/`, Go in `go/` and Rust
in `rust/`. TypeScript is the reference. A change in behavior lands in all three
in one pull request, with a [fixture](../fixtures/README.md) every client runs.
[AGENTS.md](../AGENTS.md) maps the source and lists the rules.

Every command is `./x <command>`, run from the root. `./x help` lists them.

## Work on the TypeScript client

Use Node.js 24 or newer and the Bun version in [.bun-version](../ts/.bun-version).
The package is `ts/` itself.

```sh
./x setup
./x check
./x test
./x verify
```

The first command installs the development tools and the Git hooks. The rest
work offline. `./x verify` builds the package into `ts/dist`, packs it and
installs the tarball in a temporary project outside the repository. There it
checks the types of the examples and of every TypeScript sample in the guides,
and runs [the consumer applications](../consumers/README.md) and two loopback
checks under Node and Bun:

- The [HTTP check](../ts/test/integration/http.ts) runs 128 turns in groups of
  32. It interleaves HTTP 429 retries, HTTP 401 key renewals, cancellation after
  text, and replies split inside a UTF-8 character. It checks request identity,
  token counts, output and attempt counts, and that the server sees every
  cancelled response close.
- The [tool replay check](../ts/test/integration/tools.ts) adds 96 synthetic
  compiler results in batches of four. It checks that every result reaches the
  server in order, compares reported request bytes with the HTTP body and
  repeats the final request at its exact byte limit and one byte below.

Keep runtime dependencies at zero and preserve every public entry point.

## Work on the Go client

The module is `aro.computer/ai`. aro.computer answers the go command with
this repository's `go` folder, so versions are tagged `go/vX.Y.Z`.
Use the Go version in [go/go.mod](../go/go.mod) or newer. `./x go` runs
[go.sh](ci/go.sh), which needs only Go and a POSIX shell. The script checks
formatting and module tidiness, vets the code and runs race tests on the shared
fixtures. It also builds [a consumer](../consumers/go/main.go) and every Go
sample in the guides from a separate module. CI runs the script on Linux, macOS
and Windows.

Each Go file ports one module under `ts/`. Keep the module on the standard
library. After changing a decoder, fuzz it for a minute with
`cd go && go test -run '^$' -fuzz FuzzStream -fuzztime 60s`, and commit any
failing input Go writes under `go/testdata/` with the fix. A turn must fail with
a typed error or be complete.

## Work on the Rust client

The crate is `aroai` and its library is `ai`. Versions are tagged `rust/vX.Y.Z`,
and the crate stays at `0.0.0` in the repository. Use Rust 1.85 or newer.
`./x rust` runs [rust.sh](ci/rust.sh), which needs only Rust and a POSIX shell.
The script checks formatting, runs Clippy, and tests the shared fixtures with
every feature and with none. It then packages the crate and builds
[a consumer](../consumers/rust/main.rs) and every Rust sample in the guides
against that package. CI runs the script on Linux, and on macOS and Windows
with `--tests`, which leaves out formatting, lints and docs: those come out
the same on every platform.

Each Rust file ports one module under `ts/`, like Go's. The crate runs on Tokio
and sends requests with reqwest. It starts no tasks, so dropping a future
cancels its request. Add a dependency only when the alternative is writing
cryptography or HTTP by hand. `cargo test` also damages each protocol's stream
in 400 reproducible ways: a turn must fail with a typed error or be complete.

## Protocol changes

A new protocol earns its place when an application needs a capability the
current three cannot express. It needs a real use case, replay behavior,
cancellation, token accounting and an offline failure case. Account storage,
shell tools, vector databases and agent orchestration stay in applications.

Include a small synthetic case in [fixtures](../fixtures/README.md) when
behavior should match across languages. Keep wire inputs and replay expectations
portable. Exercise runtime-specific behavior in TypeScript. Test at least one
failure that could otherwise look like a complete turn. Avoid account access,
paid calls and private transcripts.

## Check an upgrade

`./x bench` times one decoded turn per protocol in each client.
[Benchmarks](../bench/README.md) says how to compare two revisions.

`./x stress` runs [turns.ts](../ts/test/stress/turns.ts) on Node. It warms up
for 1,000 turns and samples 10,000 more, resetting the transcript every 100
turns. For a longer run use `./x stress 50000`. Compare the heap after garbage
collection, process RSS, active timers and TCP socket handles. The client and
server share a process, and pooled sockets can remain open while idle. The check
fails if more than two extra timers or socket handles remain, or on continued
growth across repeated samples.

### Compare releases

Use trusted source trees and tarballs. These commands build a local archive and
download the published version to separate directories. They do not publish or
update package pins.

```sh
work=$(mktemp -d)
mkdir "$work/released"
npm pack @arocomputer/ai@latest --ignore-scripts --pack-destination "$work/released"
./x verify "$work/proposed"
sh ts/test/integration/api.sh "$work/released/"*.tgz "$work/proposed/"*.tgz
sh ts/test/integration/apps.sh "$work/proposed/"*.tgz ../ask ../diffuse
```

[api.sh](../ts/test/integration/api.sh) checks the runtime exports of every entry
point, assignability of the public functions and the main input types. It needs a
released package with the current names, so it can't compare against 0.1.1 or
earlier. Type compatibility alone cannot prove identical behavior.

[apps.sh](../ts/test/integration/apps.sh) reads the local `origin/HEAD`
reference of each trusted repository. Fetch those refs first. The script
extracts both into temporary directories, installs locked dependencies
and substitutes the supplied archive. It runs Ask's provider and agent
loop tests on Node and Bun, rebuilds Diffuse's embedded worker, and runs
the Go Responses worker tests. It requires Go, Bun, Node and Git. Initial
dependency installation can use the network. Repeat with the released
archive to separate existing failures from regressions.

To check a model's reported usage or evaluate a local model, see the
[examples](../ts/examples/README.md#check-model-accounting). Keep paid calls
outside CI.

## Pull requests and releases

Use a descriptive branch from dev and open a PR. Add a note under the client's
Unreleased heading in [CHANGELOG.md](../CHANGELOG.md) for user-visible changes
and update examples when the public contract changes. Leave version selection to
the owner.

For infrastructure changes run `./x lint` with actionlint, ShellCheck and
jq installed. [Repository operations](operations.md) covers branch and
tag rules, required checks and the owner-approved release procedure.