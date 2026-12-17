#!/bin/sh
# Exercise imports from the public tarball in a consumer outside the repository.
set -eu
root=$(pwd)
out=${1-}
case $out in
    ""|/*) ;;
    *) out="$root/$out" ;;
esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
archive=$(npm pack --silent --ignore-scripts --pack-destination "$work")
tar -tzf "$work/$archive" > "$work/files"
LC_ALL=C sort "$work/files" > "$work/actual"
{
    printf 'package/%s\n' LICENSE NOTICE README.md package.json
    find src -name '*.ts' -type f | while IFS= read -r source; do
        module=${source#src/}
        printf 'package/dist/%s.js\npackage/dist/%s.d.ts\n' "${module%.ts}" "${module%.ts}"
    done
} | LC_ALL=C sort > "$work/expected"
diff -u "$work/expected" "$work/actual"
cp -R examples "$work/"
cd "$work"
printf '%s\n' '{"private":true,"type":"module"}' >package.json
npm install --offline --no-audit --no-fund --ignore-scripts "./$archive"
cmp "$root/LICENSE" node_modules/@arocomputer/ai/LICENSE
cmp "$root/NOTICE" node_modules/@arocomputer/ai/NOTICE
node --input-type=module <<'JS'
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
const pkg = JSON.parse(readFileSync("node_modules/@arocomputer/ai/package.json", "utf8"))
assert.equal(pkg.name, "@arocomputer/ai")
assert.equal(pkg.license, "Apache-2.0")
assert.equal(pkg.publishConfig.access, "public")
for (const field of ["dependencies", "optionalDependencies", "peerDependencies"])
  assert.deepEqual(Object.keys(pkg[field] ?? {}), [], "Unexpected " + field)
JS

"$root/node_modules/.bin/tsc" --noEmit --strict --target esnext --module nodenext \
  --allowImportingTsExtensions --types node --typeRoots "$root/node_modules/@types" \
  examples/*.ts examples/bridge/turn.ts

for runtime in node bun; do
  "$runtime" --input-type=module -e 'import { begin, refresh, models, revoke } from "@arocomputer/ai/chatgpt"'
  test "$("$runtime" examples/catalog.ts)" = "org/small responses 8192"
  test "$("$runtime" examples/structured.ts)" = "4173"
  test "$("$runtime" examples/tools.ts)" = "Preview port 4173"
  test "$("$runtime" examples/stream.ts)" = 'Retrying after 503
Preview port 4173'
  test "$("$runtime" examples/retry.ts)" = "Ready 2"
  test "$(echo hello | "$runtime" examples/bridge/turn.ts)" = "Offline echo hello"
  echo "Verified $archive with $runtime"
done

if [ -n "$out" ]; then
  mkdir "$out"
  cp "$archive" "$out/"
fi
