#!/bin/sh
# Exercise imports from the public tarball in a consumer outside the repository.
set -eu
root=$(pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
archive=$(npm pack --silent --ignore-scripts --pack-destination "$work")
cp -R examples "$work/"
cd "$work"
printf '%s\n' '{"private":true,"type":"module"}' >package.json
npm install --offline --no-audit --no-fund --ignore-scripts "./$archive"
test -f node_modules/@arocomputer/ai/LICENSE
test -f node_modules/@arocomputer/ai/NOTICE

"$root/node_modules/.bin/tsc" --noEmit --strict --target esnext --module nodenext \
  --allowImportingTsExtensions --types node --typeRoots "$root/node_modules/@types" \
  examples/*.ts examples/bridge/turn.ts

for runtime in node bun; do
  "$runtime" --input-type=module -e 'import { begin, refresh, models, revoke } from "@arocomputer/ai/chatgpt"'
  test "$("$runtime" examples/catalog.ts)" = "org/small responses 8192"
  test "$("$runtime" examples/structured.ts)" = "4173"
  test "$("$runtime" examples/tools.ts)" = "Preview port 4173"
  test "$("$runtime" examples/retry.ts)" = "Ready 2"
  test "$(echo hello | "$runtime" examples/bridge/turn.ts)" = "Offline echo hello"
  echo "Verified $archive with $runtime"
done
