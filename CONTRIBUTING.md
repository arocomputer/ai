# Contributing to Ai

Use Node.js 24 or newer and the Bun version in [.bun-version](.bun-version).
From a clean checkout run

```sh
bun install --frozen-lockfile --ignore-scripts
bunx husky    # once per clone: the pre-commit hook
bun run check
bun run test
bun run verify
```

The first command installs development dependencies. The remaining commands
work offline. Each build replaces the generated `dist/` directory.
Verification packs the library, installs that tarball into a
temporary consumer, checks example types and exercises scripts and a
loopback HTTP server under Node and Bun. With Rust installed, run `bun run bridge` to compile and
run the Rust caller. With Go installed, run `bun run go` to check the Go client. CI runs both on Linux.

[AGENTS.md](AGENTS.md) maps the source tree. Keep runtime dependencies at zero
and preserve both public entry points. Keep application policy, credential
storage and tool execution in the caller.

## Check an upgrade

Run `bun run bench` for short turns or `bun run stress` for retained
memory. [Verification](bench/README.md) covers how to compare two
tarballs, exercise Ask and Diffuse without editing either checkout, and
check reported usage. Keep paid calls outside CI.

## Protocol changes

Include a small synthetic case in [fixtures](fixtures/README.md)
when behavior should match across languages. Keep wire inputs and replay expectations portable.
Exercise runtime-specific behavior in TypeScript. Test at least one failure that could otherwise look
like a complete turn. Avoid account access, paid calls and private transcripts.

## Pull requests and releases

Use a descriptive branch from main and open a PR. Add a note under Unreleased
in [CHANGELOG.md](CHANGELOG.md) for user-visible changes and update examples
when the public contract changes. Leave version selection to the owner.

For infrastructure changes run `bun run lint` with actionlint, ShellCheck and
jq installed. [Repository operations](.github/operations.md) covers branch and
tag rules, required checks and the owner-approved release procedure.
