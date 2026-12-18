#!/bin/sh
# Run each application's real loop from its local origin/main in a disposable checkout.
set -eu
if [ "$#" -ne 3 ]; then
  echo "Usage: sh test/integration/apps.sh ai.tgz path/to/ask path/to/diffuse" >&2
  exit 2
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp "$1" "$work/ai.tgz"
for app in ask diffuse; do
  if [ "$app" = ask ]; then repo=$2; else repo=$3; fi
  git -C "$repo" log -1 --oneline origin/main
  git -C "$repo" archive --output="$work/$app.tar" origin/main
  mkdir "$work/$app"
  (
    cd "$work/$app"
    tar -xf "../$app.tar"
    bun install --frozen-lockfile --ignore-scripts
    package=node_modules/@arocomputer/ai
    mv "$package" ../"$app-pinned"
    mkdir "$package"
    tar -xzf ../ai.tgz --strip-components=1 -C "$package"
    ./node_modules/.bin/tsc
    if [ "$app" = ask ]; then
      node --test test/providers/*.test.ts test/agent/loop.test.ts
      bun test test/providers/ test/agent/loop.test.ts
    else
      ./x worker
      go test -count=1 -v ./src/agents/diffuse -run TestResponsesWorker > ../worker.log || {
        cat ../worker.log
        exit 1
      }
      cat ../worker.log
      grep -q '^--- PASS: TestResponsesWorkerReplaysReadBeforeReportAndFinish' ../worker.log
    fi
  )
done
