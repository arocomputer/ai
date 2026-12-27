#!/bin/sh
# Every command for working on Ai, here and in CI. ./x help lists them.
set -eu
cd "$(dirname "$0")"

usage() {
    cat <<'USAGE'
Usage: ./x <command>

  setup              install the pinned dependencies and the Git hooks
  check              types, lint and test; run it before a pull request
  types              TypeScript contracts
  build              build the TypeScript package into ts/dist
  test [file ...]    offline tests under Node and Bun, or one file under both
  verify             packed files, declarations, examples, guides and loopback HTTP
  bench [client]     one decoded turn per protocol in ts, go or rust; ts by default
  stress             retained memory and handles over 10,000 turns on Node
  go                 Go formatting, vet, race tests, consumer and guide samples
  rust               Rust formatting, lints, tests, docs, consumer and guide samples
  lint               lint the TypeScript; its rules are in ts/bunfig.toml
  workflows          actionlint, ShellCheck on every script, and the ruleset JSON
  evaluate           run the evaluation script against a model
  help               show this list

With no command, ./x runs check.
USAGE
}

# Bun formats, lints and typechecks here, so another version can disagree with CI.
bun_pin() {
    want=$(cat ts/.bun-version)
    have=$(bun --version 2> /dev/null || echo none)
    [ "$have" = "$want" ] || echo "x: CI uses Bun $want and this is $have, so results can differ." >&2
}
# Hooks are installed per clone, so say when a check runs without them.
hooks_hint() {
    [ -n "${CI-}" ] || [ "$(git config core.hooksPath 2> /dev/null)" = .githooks ] ||
        echo "x: this clone's Git hooks aren't installed; run ./x setup." >&2
}

command=${1:-check}
if [ "$#" -gt 0 ]; then shift; fi
case "$command" in
    help | -h | --help) usage ;;
    setup)
        bun_pin
        (cd ts && bun install --frozen-lockfile --ignore-scripts)
        git config core.hooksPath .githooks
        ;;
    check)
        bun_pin
        hooks_hint
        ./x types
        ./x lint
        ./x test
        ;;
    types) cd ts && bun run check ;;
    build) cd ts && bun run build ;;
    test)
        cd ts
        if [ "$#" -eq 0 ]; then
            bun run test
        else
            node --test "$@"
            bun test "$@"
        fi
        ;;
    verify) cd ts && bun run build && cd .. && sh scripts/ts.sh "$@" ;;
    bench)
        case "${1:-ts}" in
            ts)
                (cd ts && bun run build)
                for runtime in node bun; do
                    "$runtime" bench/ts/decode.mts
                    "$runtime" bench/ts/stream.mts
                done
                ;;
            go) cd bench/go && go test -run '^$' -bench Decode ;;
            rust) cd bench/rust && cargo run --quiet --release --locked ;;
            *) usage >&2; exit 2 ;;
        esac
        ;;
    stress) cd ts && bun run stress "$@" ;;
    go) sh scripts/go.sh ;;
    rust) sh scripts/rust.sh ;;
    lint) cd ts && bun run lint ;;
    workflows)
        actionlint
        shellcheck x scripts/*.sh .github/*/*.sh ts/test/integration/*.sh
        jq -e . .github/rulesets/*.json > /dev/null
        ;;
    evaluate) cd ts && bun run --silent evaluate "$@" ;;
    *) usage >&2; exit 2 ;;
esac