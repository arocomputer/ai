# Working on Aro AI

Aro AI streams one model turn on Bun and Node.js 24+. The caller owns credentials,
conversation history, tool execution and the decision to continue.

## Where things live

| Task | Start here |
| --- | --- |
| Change the public client or exports | `src/index.ts` |
| Change the shared turn contract | `src/turn.ts` |
| Add support for a wire format | `src/protocols/` |
| Change HTTP or server-sent events | `src/protocols/stream.ts` |
| Normalize outcomes, calls and usage | `src/protocols/result.ts` |
| Adjust opt-in retries | `src/retry.ts` |
| Resolve models.dev metadata | `src/catalog.ts` |
| Work on ChatGPT sign-in | `src/chatgpt.ts` |
| Check a public example | [Examples](examples/README.md) |
| Compare protocol behavior | [Portable fixtures](test/fixtures/README.md) |
| Verify a packed consumer | `.github/ci/package.sh` |

## Checks

Run `bun install --frozen-lockfile --ignore-scripts` once. Use `npm run check`,
`npm test` and `npm run verify` before review. Run `npm run bridge` with Rust and Go. Tests in `test/` use fixtures and local
servers. Keep provider accounts and live calls out of the suite.

## Conventions

Keep the package free of runtime dependencies. Preserve the root and
`@arocomputer/ai/chatgpt` entry points. Keep protocol-specific encoding and
decoding together. Document public contracts and external constraints.

## Skills

Run [decomment](.agents/skills/decomment/SKILL.md) explicitly before review to
trim the diff's comments and check the code behind them. Use `/decomment` in
Claude Code or `$decomment` in Codex. Edit skills in `.agents/skills/`.
`.claude/skills` links there and `CLAUDE.md` links to this file.
