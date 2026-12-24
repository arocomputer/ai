---
name: develop
description: Use when running, debugging or changing Ai in TypeScript, Go or Rust, including verification, examples and guides.
---

# Developing Ai

Read `AGENTS.md` and the relevant guide under `docs/` before changing behavior. TypeScript is the reference. Each Go and Rust file ports one module under `ts/`, so change all three clients in the same pull request and pin portable behavior in a fixture that every client runs.

## Rules

- Keep the TypeScript and Go clients free of runtime dependencies, keep the Rust crate on Tokio and reqwest, and leave application policy, credential storage and tool execution in the caller.
- Keep `ts/index.ts` for package exports. Internal modules import their dependencies directly. Keep wire encoding and decoding together, and keep provider-specific data out of other protocols.
- A catalog entry never authorizes sending credentials. Treat streamed text as provisional, validate the whole call batch before exposing calls, and never replay delivered text.
- Preserve the distinction between missing and zero usage. Keep public contracts and non-obvious constraints documented.
- Write guides for all three languages. Follow each TypeScript sample in `docs/` directly with its Go sample and then its Rust one, and say where Go or Rust differs. Every sample is a whole file, and the checks compile them.

## Commands

```sh
./x setup
./x check
./x test
./x verify
./x go
./x rust
./x lint
```

Use `./x bench` for short turns, `./x stress` for retained memory, and `./x evaluate` for a model evaluation. Keep provider accounts, live calls and operator credentials out of tests. Report skipped checks and missing tools.
