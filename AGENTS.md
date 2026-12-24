# Working on Ai

Ai streams one model turn from TypeScript, on Node.js 24+ and Bun, and from Go.
Applications own the
conversation, credentials, permissions, tool execution and decision to continue.
Keep both clients free of runtime dependencies.

## Commands

Use the Bun version in [.bun-version](.bun-version). Run commands from the root. `./x help` lists the same scripts CI runs.

| Command | What it checks |
| --- | --- |
| `./x setup` | Install the pinned development tools and the pre-commit hook |
| `./x check` | TypeScript contracts |
| `./x test` | Offline tests under Node and Bun |
| `./x verify` | Packed files, declarations, example and guide sample types, and loopback HTTP in a separate consumer |
| `./x bench` | Short-turn latency and throughput against loopback fetch |
| `./x stress` | Retained memory and handles over 10,000 turns on Node |
| `./x go` | Format-check, vet and race-test the native Go client against portable fixtures, then build a consumer and the guides' Go samples from a separate module |
| `./x bridge` | Rust caller using the Node bridge |
| `./x lint` | TypeScript with `bun lint` (rules in `bunfig.toml`); actions, shell scripts and ruleset JSON with actionlint, ShellCheck and jq |
| `sh .github/rulesets/check.sh` | Compare live GitHub rulesets with the repository using authenticated `gh` and jq |

Run check, test and verify before review. Run `./x go` for Go or shared fixture changes. Run bridge for example, package
or bridge changes and lint for infrastructure changes. Report skipped checks
and missing tools. Keep provider accounts, live calls and operator credentials
out of tests. Run hosted checks only by explicit request outside CI.
See [verification](bench/README.md) for commands and scope.

## Where things live

| Task | Start here |
| --- | --- |
| Native Go client, one file per `ts/` module | `go/`, its topic packages and `fixtures/` |
| Public exports and shared types | `ts/index.ts`, `ts/turn.ts` |
| Client setup, streaming, retries and typed tools | `ts/client/` |
| models.dev discovery and cost estimates | `ts/models/catalog.ts`, `ts/models/cost.ts` |
| Protocol encoders, decoders and turn validation | `ts/protocols/` |
| Trusted endpoints and account connections | `ts/providers/` |
| HTTP, SSE, JSON, deadlines and byte limits | `ts/transport/` |
| Validator schemas and the scripted test model | `ts/schema.ts`, `ts/script.ts`, `go/aitest/` |
| Public guide and identity | [Docs](docs/README.md), [brand assets](.github/brand) |
| Application examples | [Examples](examples/README.md) |
| Protocol fixtures and packed examples | [Fixtures](fixtures/README.md), [consumer](test/consumer/README.md) |
| HTTP, upgrades and performance | `test/integration/`, `test/stress/`, `bench/` |
| Package checks and CI | `.github/ci/`, `.github/workflows/ci.yml` |
| Triage labels by client and part | `.github/labels.json` |
| Repository settings and releases | [Operations](.github/operations.md), [changelog](CHANGELOG.md) |

Keep `ts/index.ts` for package exports. Internal modules import their dependencies
directly. The topic entry points map to `ts/models/index.ts`,
`ts/protocols/index.ts`, `ts/script.ts` for `/test`, and `openrouter.ts`,
`opencode.ts` and `chatgpt.ts` in `ts/providers/`. Go has a package for each
topic except protocols, and calls its test package `aitest`.

## Working rules

- Preserve unrelated work. Use a descriptive `<type>/<slug>` branch from
  `dev`, stage explicit paths and sign off commits. Ship through a PR.
  Leave merging to the owner unless they explicitly authorize it.
- Write the product name **Ai**. Keep the npm scope and imports lowercase.
  Each client installs by the product's plain name in its ecosystem's form:
  `@arocomputer/ai` on npm, `aro.computer/ai` in Go. The language appears
  only in folders, tags and labels (`go/`, `go/v0.2.0`, `go: client`, and
  `ts/`, `ts/v0.2.0`, `ts: client`). Each client has its own version and
  releases on its own.
- Preserve `@arocomputer/ai` and its topic entry points. Keep wire
  encoding and decoding together. Keep provider-specific data out of other
  protocols. A catalog entry never authorizes sending credentials.
- Treat streamed text as provisional. Validate the entire call batch before
  exposing calls. Never dispatch tools, silently change providers or replay
  delivered text. Preserve the distinction between missing and zero usage.
- Add focused regressions using synthetic inputs. Put portable cases in
  `fixtures/`. Document public contracts and non-obvious constraints.
  Update affected examples and docs with the code.
- TypeScript is the reference. Change behavior in both `ts/` and `go/`
  with a fixture both clients run. Keep the Go module on the standard library.
- Write the guides for both languages. Follow each `ts` sample in `docs/` directly
  with its `go` one, and say in the text where Go differs. The site shows the pair
  as one sample with a switch. Every sample is a whole file, and `./x verify` and
  `./x go` compile them.
- Pin Actions by full commit SHA. Keep PR jobs read-only. Preserve the
  `ci` check and its failure behavior. Coordinate any required check
  change with the live GitHub ruleset.

## Issues

- A bug report includes the reproduction, expected and actual result, and the package version or commit, runtime version and OS. Use synthetic values and never paste credentials or private transcripts.
- A feature idea says what the application is trying to do, what it uses today and what a successful turn looks like.
- Report vulnerabilities privately as [SECURITY.md](SECURITY.md) says.

## Releases

- Record user-visible changes in `CHANGELOG.md` under the client they reach,
  `## ts/Unreleased` or `## go/Unreleased`, using `### New`, `### Improved`
  or `### Fixed`. A release with a lot in it opens with `### Highlights`: up to
  four new or improved things, each `**Short title.** One or two sentences.`,
  and not repeated in the lists below. The site shows those and folds the rest. A change to both clients gets a line in each. Leave out
  empty headings. A section with notes needs a title line above its lists.
  Keep both Unreleased sections on top and the releases of both clients below
  them in one list, newest first, the higher version first on the same day.
- Keep a bullet to one sentence where you can. Give it at most one link, at
  its end, and only when the reader needs the page to act. Link each page once
  per release. Put in backticks only what the reader types or looks up. Start
  a breaking change with `**Breaking:**`, exactly so: the site folds Improved
  and Fixed behind their counts but always shows those.
- **Ask the owner which client and exact version to release and wait for
  their answer.** If the owner already specified it for this release, use that
  version. Go's `v0.1.0` is taken: Go's module proxy cached it from a tag
  since deleted, so the first Go release is `v0.1.1` or later. Never
  choose a number, infer a bump from the changes or apply a version schedule.
- Confirm the intended action. Running the release workflow only opens the
  release pull request; merging that pull request is the release. A version
  suggestion or a successful check alone grants no release authority.
- Follow the [release procedure](.github/operations.md#releases). Only run
  the workflow, merge its pull request, push a tag or approve the `Release` environment when the owner
  authorizes it for the exact version. Never publish to npm from a machine:
  the Release workflow does it.

## Skills

Skills live in `.agents/skills/`, one `SKILL.md` each, with any scripts beside it. Codex, OpenCode, Pi and Cursor read that folder. Claude Code reads only `.claude/skills`, which this repository does not keep. `CLAUDE.md` links to this file.

Project skills:

| Skill | Mode | Use |
| --- | --- | --- |
| [check](.agents/skills/check/SKILL.md) | Explicit | Run the checks and fix what they find |
| [review](.agents/skills/review/SKILL.md) | Explicit | Review the current change before a pull request |
| [learn](.agents/skills/learn/SKILL.md) | Explicit | Move non-obvious session findings into `AGENTS.md` |
| [develop](.agents/skills/develop/SKILL.md) | Model | Run, debug or change the TypeScript and Go clients |
| [tests](.agents/skills/tests/SKILL.md) | Model | Write and fix Node, Bun, Go and fixture tests |
| [release](.agents/skills/release/SKILL.md) | Model | Changelog and release rules for each client |

Run explicit-only skills by name: `$name` in Codex, `@name` in OpenCode, `/skill:name` in Pi. Model skills are offered when the description matches.

Shared skills are copies pinned in `.agents/skills.json`: `writing`, `decomment` and `unslop` come from [arocomputer/plugins](https://github.com/arocomputer/plugins). `unslop` is based on pstack's unslop by Lauren Tan, under the MIT License. Don't edit shared copies here. Change a skill in its source; the weekly `skills` workflow opens a pull request with the new version, and CI fails when a copy differs from its pin.

## Decomment

What the `decomment` skill needs to know about this repository.

- **What we can't change:** Node.js, Bun, Go's toolchain and standard library, provider protocols and OAuth.
- **Checks:** `./x check`, `./x test` and `npm pack --dry-run`, and `./x go` when Go or a fixture changed.
