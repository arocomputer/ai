---
name: tests
description: Use when writing, fixing or reviewing tests under ts/test/, Go or Rust tests and fixtures in Ai.
---

# Ai's tests

`./x test` runs the offline suite under Node and Bun. Tests never call a network or a real model.

## Rules

- Add one focused regression for each behavior change using synthetic inputs.
- Put portable cases in `fixtures/` when behavior should match across languages. Exercise runtime-specific behavior in TypeScript.
- Test at least one failure that could otherwise look like a complete turn. Keep account access, paid calls and private transcripts out.
- If a decoder changes, run the Go fuzz target for a minute with `cd go && go test -run '^$' -fuzz FuzzStream -fuzztime 60s` and commit any failing input under `go/testdata/` with the fix.
- Update examples and guides when a public contract changes. Run `./x verify`, `./x go` for Go or shared fixture changes and `./x rust` for Rust or shared fixture changes.
- Report the focused commands you ran and any check or tool you skipped.
