# Working on Ai

Ai is one library in three languages. Each client streams a single model turn
and returns text, proposed tool calls, usage and an outcome. The application
keeps the conversation, credentials, permissions, tool execution and the
decision to continue.

| Client | Folder | Installs as | Runs on | Depends on |
| --- | --- | --- | --- | --- |
| TypeScript | `ts/` | `@arocomputer/ai` | Node.js 24+ and Bun | Nothing |
| Go | `go/` | `aro.computer/ai` | Go 1.27+ | The standard library |
| Rust | `rust/` | The crate `aroai`, library `ai` | Rust 1.85+ on Tokio | Tokio, reqwest and serde |

TypeScript is the reference. A change in behavior lands in all three clients in
one pull request, with a case in `fixtures/` that every client runs.

## Where things live

```
ts/  go/  rust/     the three clients, each a whole package
fixtures/           cases every client must pass
docs/               the public guides, with a sample per language
consumers/          one application per language that installs the packed client
bench/              the same benchmark in each client
scripts/            the scripts behind ./x
.github/workflows/  CI, releases, docs and triage
x                   every command
```

Each client has the same parts. Find one by its row.

| Part | TypeScript | Go | Rust |
| --- | --- | --- | --- |
| Public exports, shared types and errors | `ts/index.ts`, `ts/turn.ts` | `go/turn.go`, `go/errors.go` | `rust/lib.rs`, `turn.rs`, `error.rs` |
| Client setup, streaming, retries, typed tools and probes | `ts/client/` | `go/connect.go`, `stream.go`, `retry.go`, `tools.go`, `parse.go`, `probe.go` | `rust/client/` |
| Protocol encoders, decoders and turn validation | `ts/protocols/` | `go/responses.go`, `chat.go`, `anthropic.go`, `result.go` | `rust/protocols/` |
| HTTP, SSE, JSON, deadlines and byte limits | `ts/transport/` | `go/send.go`, `sse.go`, `fetch.go`, `url.go`, `go/internal/js/` | `rust/transport/` |
| Trusted endpoints and account sign-in | `ts/providers/` | `go/endpoints.go`, `go/chatgpt/`, `go/openrouter/`, `go/opencode/` | `rust/providers/` |
| Catalog, cost, budgets and discovery | `ts/models/` | `go/models/` | `rust/models/` |
| Key checks | None yet | `go/credentials/` | `rust/credentials.rs` |
| Schemas from a validator or a type | `ts/schema.ts` | `go/tools.go` | `rust/schema.rs` |
| The scripted test model | `ts/script.ts` | `go/test/` | `rust/script.rs` |
| Tests | `ts/test/` | `go/*_test.go` | `rust/tests/`, and beside the code |
| Example applications | `ts/examples/` | `go/example_test.go` | None yet |

Rust's folders match TypeScript's, and its source sits in `rust/` itself, with
no `src/`. Go's main package stays in one folder: a Go package is one
directory, and splitting it would change what people import.

What an application imports beyond the main package:

| Topic | TypeScript | Go | Rust |
| --- | --- | --- | --- |
| Models | `/models`, from `ts/models/index.ts` | `/models` | `ai::models` |
| Protocol clients | `/protocols`, from `ts/protocols/index.ts` | The main package | `ai::protocols` |
| Scripted model | `/test`, from `ts/script.ts` | `/test` | `ai::test` |
| Account sign-in | `/openrouter`, `/opencode`, `/chatgpt`, from `ts/providers/` | `/openrouter`, `/opencode`, `/chatgpt` | `ai::providers` |
| Key checks | None yet | `/credentials` | `ai::credentials` |

`ts/index.ts` holds only the package's exports. Modules inside `ts/` import each
other directly. The npm package is `ts/` itself: its `package.json`, lock file
and TypeScript settings live there, beside the source, `test/` and `examples/`.

The rest of the repository:

| For | Read |
| --- | --- |
| The public guides and the brand | [Docs](docs/README.md), [brand assets](.github/brand) |
| Fixtures and the consumer applications | [Fixtures](fixtures/README.md), [consumer](consumers/README.md) |
| What each check covers | [Contributing](CONTRIBUTING.md) |
| Benchmarks of all three clients | [Bench](bench/README.md) |
| Triage labels by client and part | `.github/labels.json` |
| Repository settings and the release procedure | [Operations](.github/operations.md), [changelog](CHANGELOG.md) |

## Commands

Use the Bun version in [.bun-version](ts/.bun-version) and run from the root.
`./x help` lists these, and CI runs the same scripts.

| Command | What it checks |
| --- | --- |
| `./x setup` | Installs the pinned development tools and the pre-commit hook |
| `./x check` | `types`, `lint` and `test`: the TypeScript client, before a pull request |
| `./x types` | TypeScript contracts |
| `./x lint` | TypeScript with `bun lint` (rules in `ts/bunfig.toml`) |
| `./x build` | Builds the TypeScript package into `ts/dist` |
| `./x test` | Offline tests under Node and Bun |
| `./x verify` | The packed npm package from a separate consumer: files, declarations, examples, guide samples and loopback HTTP |
| `./x go` | Go formatting, vet and race tests on the fixtures, then a consumer and the guides' Go samples from a separate module |
| `./x rust` | Rust formatting, Clippy, tests on the fixtures and docs, then a consumer and the guides' Rust samples against the packaged crate |
| `./x workflows` | Workflows, shell scripts and ruleset JSON with actionlint, ShellCheck and jq |
| `./x bench` | One decoded turn per protocol; `./x bench go` and `./x bench rust` for the others |
| `./x stress` | Retained memory and handles over 10,000 turns on Node |
| `./x evaluate` | Runs the evaluation script against a model you name |
| `sh .github/rulesets/check.sh` | Compares the live GitHub rulesets with the repository, using authenticated `gh` and jq |

| You changed | Run before review |
| --- | --- |
| Anything | `./x check` and `./x verify` |
| `go/` or `fixtures/` | `./x go` |
| `rust/` or `fixtures/` | `./x rust` |
| Workflows, shell scripts or rulesets | `./x workflows` |

`./x go` and `./x rust` need only that language's tools and a POSIX shell.
Report every check you skipped and every tool you were missing. Tests use no
provider account, live call or operator credential. Run hosted checks outside
CI only when asked.

## Rules

### What a turn guarantees

- Streamed text is provisional until the reply arrives.
- Validate the whole batch of tool calls before exposing any of them.
- Never dispatch a tool, change providers silently or replay delivered text.
- Keep missing usage apart from zero usage.
- A catalog entry never authorizes sending credentials.

### Changing a client

- Keep the TypeScript and Go clients free of runtime dependencies. Keep the
  Rust crate on Tokio and reqwest, and add a dependency only when the
  alternative is writing cryptography or HTTP by hand.
- Preserve `@arocomputer/ai` and its topic entry points.
- Keep a protocol's encoding and decoding together, and keep one provider's
  data out of the other protocols.
- Add a focused regression with synthetic inputs. Put it in `fixtures/` when
  every client should pass it.
- Document public contracts and constraints a reader wouldn't guess. Update the
  examples and docs the change touches.

### Names

- The product is **Ai**. The npm scope and imports stay lowercase.
- Each client installs by the product's plain name in its ecosystem's form:
  `@arocomputer/ai` on npm and `aro.computer/ai` in Go. On crates.io the plain
  name belongs to someone else, so the crate is `aroai` and its library is `ai`.
- The language appears only in folders, tags and labels: `ts/`, `ts/v0.2.0` and
  `ts: client`, and the same for `go` and `rust`.
- Each client has its own version and releases on its own.

### Guides

- Write every guide for all three languages. Each `ts` sample in `docs/` is
  followed directly by its `go` one and then its `rs` one. The site shows them
  as one sample with a switch.
- Say in the text where Go or Rust differs.
- Every sample is a whole file. `./x verify`, `./x go` and `./x rust` compile
  them.

### Pull requests

- Preserve unrelated work.
- Branch from `dev` as `<type>/<slug>`, stage explicit paths and sign off
  commits.
- Ship through a pull request. Leave merging to the owner unless they
  explicitly authorize it.

### CI

- Pin Actions by full commit SHA and keep pull request jobs read-only.
- Preserve the `ci` check and the way it fails. Coordinate any change to the
  required checks with the live GitHub ruleset.

## Issues

- A bug report includes the reproduction, the expected and actual result, the
  package version or commit, the runtime version and the OS. Use synthetic
  values and never paste credentials or private transcripts.
- A feature idea says what the application is trying to do, what it uses today
  and what a successful turn looks like.
- Report vulnerabilities privately, as [SECURITY.md](SECURITY.md) says.

## Releases

### The changelog

- Record a user-visible change in `CHANGELOG.md` under the client it reaches:
  `## ts/Unreleased`, `## go/Unreleased` or `## rust/Unreleased`. A change to
  several clients gets a line in each.
- Use `### New`, `### Improved` and `### Fixed`, and leave out empty headings.
  A section with notes needs a title line above its lists.
- A release with a lot in it opens with `### Highlights`: up to four new or
  improved things, each `**Short title.** One or two sentences.`, and not
  repeated in the lists below. The site shows those and folds the rest.
- Keep a bullet to one sentence where you can. Give it at most one link, at its
  end, and only when the reader needs the page to act. Link each page once per
  release. Put in backticks only what the reader types or looks up.
- Start a breaking change with `**Breaking:**`, exactly so. The site folds
  Improved and Fixed behind their counts but always shows those.
- Keep the Unreleased sections on top and the releases of every client below
  them in one list, newest first, the higher version first on the same day.

### Releasing

- **Ask the owner which client and exact version to release and wait for
  their answer.** If the owner already named it for this release, use that
  version. Never choose a number, infer a bump from the changes or apply a
  version schedule.
- Go's `v0.1.0` is taken: Go's module proxy cached it from a tag since deleted,
  so the first Go release is `v0.1.1` or later.
- The Rust crate stays at `0.0.0` in the repository. Its release workflow sets
  the tag's version when it packages the crate.
- Confirm the intended action. Running the release workflow only opens the
  release pull request. Merging that pull request is the release. A version
  suggestion or a passing check grants no authority to release.
- Follow the [release procedure](.github/operations.md#releases). Run the
  workflow, merge its pull request, push a tag or approve the `Release`
  environment only when the owner authorizes it for the exact version.
- Never publish to npm or crates.io from a machine. The Release workflow does
  it.

## Skills

Ai's own workflows live in `.opencode/skills/`. OpenCode offers each to the
model when its description matches.

| Skill | Use |
| --- | --- |
| [develop](.opencode/skills/develop/SKILL.md) | Run, debug or change the three clients |
| [tests](.opencode/skills/tests/SKILL.md) | Write and fix Node, Bun, Go, Rust and fixture tests |
| [release](.opencode/skills/release/SKILL.md) | Changelog and release rules for each client |

Commands live in `.opencode/commands/`. They are explicit and take
`$ARGUMENTS`: `/check`, `/review`, `/learn`, `/writing`, `/unslop`,
`/decomment` and `/optimize`.

The prose commands are adapted from
[arocomputer/plugins](https://github.com/arocomputer/plugins) and pstack's
unslop by Lauren Tan. Their MIT license and credit are in
[.opencode/commands/LICENSE](.opencode/commands/LICENSE).

## Decomment

What the `/decomment` command needs to know about this repository.

- **What we can't change:** Node.js, Bun, Go's toolchain and standard library, Rust's toolchain and the crates it depends on, provider protocols and OAuth.
- **Checks:** `./x check` and `./x verify`, `./x go` when Go or a fixture changed, and `./x rust` when Rust or a fixture changed.

## Optimize

What the `/optimize` command needs to know about this repository.

- **Contracts:** each client's public exports, what a turn guarantees, and the cases in `fixtures/`, which all three clients pass.
- **Benchmarks:** `./x bench`, `./x bench go` and `./x bench rust` for one decoded turn per protocol, and `./x stress` for retained memory.
- **Checks:** `./x check` and `./x verify`, `./x go` when Go or a fixture changed, and `./x rust` when Rust or a fixture changed.
