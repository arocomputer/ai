#!/bin/sh
# Every command for working on Ai, here and in CI. ./x help lists them.
set -eu
cd "$(dirname "$0")"

usage() {
    cat <<'USAGE'
Usage: ./x <command>

  setup              install the pinned dependencies and the Git hooks
  check              TypeScript contracts
  test [file ...]    offline tests under Node and Bun, or one file under both
  verify             packed files, declarations, examples, guides and loopback HTTP
  bench              short-turn latency and throughput against loopback fetch
  stress             retained memory and handles over 10,000 turns on Node
  go                 Go formatting, vet, race tests, consumer and guide samples
  rust               Rust formatting, lints, tests, docs, consumer and guide samples
  bridge             Rust caller using the Node bridge
  lint               TypeScript, Actions, shell scripts and ruleset JSON
  evaluate           run the evaluation script against a model
  help               show this list

With no command, ./x runs check.
USAGE
}

command=${1:-check}
if [ "$#" -gt 0 ]; then shift; fi
case "$command" in
    help | -h | --help) usage ;;
    setup)
        bun install --frozen-lockfile --ignore-scripts
        bunx husky
        ;;
    check) bun run check ;;
    test)
        if [ "$#" -eq 0 ]; then
            bun run test
        else
            node --test "$@"
            bun test "$@"
        fi
        ;;
    verify) bun run verify ;;
    bench) bun run bench ;;
    stress) bun run stress ;;
    go) bun run go ;;
    rust) bun run rust ;;
    bridge) bun run bridge ;;
    lint) bun run lint ;;
    evaluate) bun run evaluate ;;
    *) usage >&2; exit 2 ;;
esac
