# Contributing to Ai

Use Node.js 24 or newer and the Bun version in [.bun-version](.bun-version).
Run these commands in a clean checkout.

```sh
bun install --frozen-lockfile --ignore-scripts
bunx husky    # once per clone: the pre-commit hook
bun run check
bun run test
bun run verify
```

The first command installs development dependencies. The remaining commands
work offline. Each build replaces the generated `dist/` directory.
Verification packs the library and installs the tarball in a temporary
consumer. It checks the types of the examples and of every TypeScript sample in
the guides, and runs the scripts and a loopback HTTP
server under Node and Bun. With Rust installed, run `bun run bridge` to
compile and run the Rust caller. CI runs it on Linux.

## Work on the Go client

The module is `aro.computer/ai`. aro.computer answers the go command with
this repository's `go` folder, so versions are tagged `go/vX.Y.Z`.
Use the Go version in [go/go.mod](go/go.mod) or newer. `bun run go` runs
[go.sh](.github/ci/go.sh). With only Go and a POSIX shell, you can run
`sh .github/ci/go.sh` without Node or Bun. The script checks formatting
and module tidiness, vets the code and runs race tests on the shared
fixtures. It also builds [a consumer](test/consumer/go/main.go) and every Go
sample in the guides from a separate module. CI runs the script on Linux, macOS and Windows.

TypeScript is the reference. Each Go file ports one module under `ts/`, so
change both in the same pull request and pin the behavior in a
[fixture](fixtures/README.md) that both clients run. Keep the module on the
standard library. After changing a decoder, fuzz it for a minute with
`cd go && go test -run '^$' -fuzz FuzzStream -fuzztime 60s`, and commit any
failing input Go writes under `go/testdata/` with the fix.

[AGENTS.md](AGENTS.md) maps the source tree. Keep runtime dependencies at zero
and preserve both public entry points. Keep application policy, credential
storage and tool execution in the caller.

## Check an upgrade

Run `bun run bench` for short turns or `bun run stress` for retained
memory. [Verification](bench/README.md) covers how to compare two
tarballs, test Ask and Diffuse without editing either checkout, and
check reported usage. Keep paid calls outside CI.

## Protocol changes

Include a small synthetic case in [fixtures](fixtures/README.md)
when behavior should match across languages. Keep wire inputs and replay expectations portable.
Exercise runtime-specific behavior in TypeScript. Test at least one failure that could otherwise look
like a complete turn. Avoid account access, paid calls and private transcripts.

## Pull requests and releases

Use a descriptive branch from dev and open a PR. Add a note under the client's
Unreleased heading in [CHANGELOG.md](CHANGELOG.md) for user-visible changes and update examples
when the public contract changes. Leave version selection to the owner.

For infrastructure changes run `bun run lint` with actionlint, ShellCheck and
jq installed. [Repository operations](.github/operations.md) covers branch and
tag rules, required checks and the owner-approved release procedure.
