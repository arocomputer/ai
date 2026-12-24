---
name: check
description: Run Ai's checks and fix what they find.
disable-model-invocation: true
---

# Checks

Run `./x check`, `./x test` and `./x verify` from the repository root. Fix failures starting with the narrowest command: `./x check` for TypeScript contracts, one test file with `node --test test/<name>.test.ts` or `bun test test/<name>.test.ts`, then the full suite.

For Go or shared fixture changes, run `./x go`. For example, package or bridge changes, run `./x bridge`. For infrastructure changes, run `./x lint`; it needs actionlint, ShellCheck and jq.

Keep each fix focused on the failure. Rerun every command that failed and report what passed, what was skipped and any missing tool.
