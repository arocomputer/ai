# Working on Ai

Ai streams one model turn on Node.js 24+ and Bun. Applications own the
conversation, credentials, permissions, tool execution and decision to continue.
Keep the library free of runtime dependencies.

## Commands

Use the Bun version in [.bun-version](.bun-version). Run commands from the root.

| Command | What it checks |
| --- | --- |
| `bun install --frozen-lockfile --ignore-scripts` | Install the pinned development tools |
| `bunx husky` | Install the pre-commit hook, once per clone |
| `bun run check` | TypeScript contracts |
| `bun run test` | Offline tests under Node and Bun |
| `bun run verify` | Packed files, declarations, example types and loopback HTTP in a separate consumer |
| `bun run bench` | Short-turn latency and throughput against loopback fetch |
| `bun run stress` | Retained memory and handles over 10,000 turns on Node |
| `bun run go` | Vet and race-test the native Go client against portable fixtures |
| `bun run bridge` | Go and Rust callers using the Node bridge |
| `bun run lint` | TypeScript with `bun lint` (rules in `bunfig.toml`); actions, shell scripts and ruleset JSON with actionlint, ShellCheck and jq |
| `sh .github/rulesets/check.sh` | Compare live GitHub rulesets with the repository using authenticated `gh` and jq |

Run check, test and verify before review. Run `bun run go` for Go or shared fixture changes. Run bridge for example, package
or bridge changes and lint for infrastructure changes. Report skipped checks
and missing tools. Keep provider accounts, live calls and operator credentials
out of tests. Run hosted checks only by explicit request outside CI.
See [verification](bench/README.md) for commands and scope.

## Where things live

| Task | Start here |
| --- | --- |
| Native Go client | `go/` and `test/fixtures/` |
| Public exports and shared types | `src/index.ts`, `src/turn.ts` |
| Client setup, streaming, retries and typed tools | `src/client/` |
| models.dev discovery and cost estimates | `src/models/catalog.ts`, `src/models/cost.ts` |
| Protocol encoders, decoders and turn validation | `src/protocols/` |
| Trusted endpoints and account connections | `src/providers/` |
| HTTP, SSE, JSON, deadlines and byte limits | `src/transport/` |
| Public guide and identity | [Docs](docs/README.md), [brand assets](.github/brand) |
| Application examples | [Examples](examples/README.md) |
| Protocol fixtures and packed examples | [Fixtures](test/fixtures/README.md), [consumer](test/consumer/README.md) |
| HTTP, upgrades and performance | `test/integration/`, `test/stress/`, `bench/` |
| Package checks and CI | `.github/ci/`, `.github/workflows/ci.yml` |
| Repository settings and releases | [Operations](.github/operations.md), [changelog](CHANGELOG.md) |

Keep `src/index.ts` for package exports. Internal modules import their dependencies
directly. The separate `@arocomputer/ai/chatgpt` entry point maps to
`src/providers/chatgpt.ts`.

## Working rules

- Preserve unrelated work. Use a descriptive `<type>/<slug>` branch from
  `main`, stage explicit paths and sign off commits. Ship through a PR.
  Leave merging to the owner unless they explicitly authorize it.
- Write the product name **Ai**. Keep the npm scope and imports lowercase.
- Preserve both `@arocomputer/ai` and `@arocomputer/ai/chatgpt`. Keep wire
  encoding and decoding together. Keep provider-specific data out of other
  protocols. A catalog entry never authorizes sending credentials.
- Treat streamed text as provisional. Validate the entire call batch before
  exposing calls. Never dispatch tools, silently change providers or replay
  delivered text. Preserve the distinction between missing and zero usage.
- Add focused regressions using synthetic inputs. Put portable cases in
  `test/fixtures/`. Document public contracts and non-obvious constraints.
  Update affected examples and docs with the code.
- Pin Actions by full commit SHA. Keep PR jobs read-only. Preserve the
  `ci` check and its failure behavior. Coordinate any required check
  change with the live GitHub ruleset.

## Releases

- Record user-visible changes under `## Unreleased` in `CHANGELOG.md` using
  `### New`, `### Improved` or `### Fixed`. Leave out empty headings.
- **Ask the owner which exact version to release and wait for their answer.**
  If the owner already specified it for this release, use that version. Never
  choose a number, infer a bump from the changes or apply a version schedule.
- Confirm the intended action. Preparing the release pull request and
  requesting the release (`.github/release/release.sh`, in either step) are
  separate steps. A version suggestion, a successful check or a merge alone
  grants no release authority.
- Follow the [release procedure](.github/operations.md#releases). Only run
  `release.sh`, push a tag or approve the `Release` environment when the owner
  authorizes it for the exact version. Never publish to npm from a machine:
  the Release workflow does it.

## Skills

Run [decomment](.agents/skills/decomment/SKILL.md) explicitly before review to
trim the diff's comments and check the code behind them. Use `$decomment` in
Codex. Edit skills in `.agents/skills/`. Claude Code reads skills only from `.claude/skills`, which this repository
doesn't keep. `CLAUDE.md` links to this file.
