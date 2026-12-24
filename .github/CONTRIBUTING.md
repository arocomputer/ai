# Contributing to Ai

Use Node.js 24 or newer and the Bun version in [.bun-version](../.bun-version).
Run these commands in a clean checkout.

```sh
./x setup
./x check
./x test
./x verify
```

The first command installs development dependencies and the pre-commit hook. The remaining commands
work offline. Each build replaces the generated `dist/` directory.
Verification packs the library and installs the tarball in a temporary
consumer. It checks the types of the examples and of every TypeScript sample in
the guides, and runs the scripts and a loopback HTTP
server under Node and Bun.

## Work on the Go client

The module is `aro.computer/ai`. aro.computer answers the go command with
this repository's `go` folder, so versions are tagged `go/vX.Y.Z`.
Use the Go version in [go/go.mod](../go/go.mod) or newer. `./x go` runs
[go.sh](ci/go.sh). With only Go and a POSIX shell, you can run
`sh .github/ci/go.sh` without Node or Bun. The script checks formatting
and module tidiness, vets the code and runs race tests on the shared
fixtures. It also builds [a consumer](../test/consumer/go/main.go) and every Go
sample in the guides from a separate module. CI runs the script on Linux, macOS and Windows.

TypeScript is the reference. Each Go file ports one module under `ts/`, so
change both in the same pull request and pin the behavior in a
[fixture](../fixtures/README.md) that every client runs. Keep the module on the
standard library. After changing a decoder, fuzz it for a minute with
`cd go && go test -run '^$' -fuzz FuzzStream -fuzztime 60s`, and commit any
failing input Go writes under `go/testdata/` with the fix.

## Work on the Rust client

The crate is `aroai` and its library is `ai`. Versions are tagged `rust/vX.Y.Z`,
and the crate stays at `0.0.0` in the repository. Use Rust 1.85 or newer.
`./x rust` runs [rust.sh](ci/rust.sh). With only Rust and a POSIX shell,
you can run `sh .github/ci/rust.sh` without Node or Bun. The script checks
formatting, runs Clippy, and tests the shared fixtures with every feature and
with none. It then packages the crate and builds
[a consumer](../test/consumer/rust/main.rs) and every Rust sample in the guides
against that package. CI runs the script on Linux, macOS and Windows.

Each Rust file ports one module under `ts/`, like Go's. Change all three clients
in the same pull request and pin the behavior in a fixture. The crate runs on
Tokio and sends requests with reqwest. It starts no tasks, so dropping a future
cancels its request. Add a dependency only when the alternative is writing
cryptography or HTTP by hand.

[AGENTS.md](../AGENTS.md) maps the source tree. Keep the TypeScript and Go clients'
runtime dependencies at zero and preserve every public entry point. Keep application policy, credential
storage and tool execution in the caller.

## Check an upgrade

Run `./x bench` for short turns or `./x stress` for retained
memory. [Verification](../bench/README.md) covers how to compare two
tarballs, test Ask and Diffuse without editing either checkout, and
check reported usage. Keep paid calls outside CI.

## Protocol changes

A new protocol earns its place when an application needs a capability the
current three cannot express. It needs a real use case, replay behavior,
cancellation, token accounting and an offline failure case. Account storage,
shell tools, vector databases and agent orchestration stay in applications.

Include a small synthetic case in [fixtures](../fixtures/README.md)
when behavior should match across languages. Keep wire inputs and replay expectations portable.
Exercise runtime-specific behavior in TypeScript. Test at least one failure that could otherwise look
like a complete turn. Avoid account access, paid calls and private transcripts.

## Pull requests and releases

Use a descriptive branch from dev and open a PR. Add a note under the client's
Unreleased heading in [CHANGELOG.md](../CHANGELOG.md) for user-visible changes and update examples
when the public contract changes. Leave version selection to the owner.

For infrastructure changes run `./x lint` with actionlint, ShellCheck and
jq installed. [Repository operations](operations.md) covers branch and
tag rules, required checks and the owner-approved release procedure.
