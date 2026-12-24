#!/bin/sh
# Pack the built npm package from ts/ and exercise it from a consumer outside
# the repository. Run ./x verify, which builds first. With a folder as the
# argument, the tarball is left there.
set -eu
cd "$(dirname "$0")/../.."
repo=$(pwd)
out=${1-}
case $out in
    ""|/*) ;;
    *) out="$repo/$out" ;;
esac
root=$repo/ts
cd "$root"
# npm takes the license files from the package's own folder.
cp "$repo/LICENSE" "$repo/NOTICE" .
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
archive=$(npm pack --silent --ignore-scripts --pack-destination "$work")
tar -tzf "$work/$archive" > "$work/files"
LC_ALL=C sort "$work/files" > "$work/actual"
{
    printf 'package/%s\n' LICENSE NOTICE README.md package.json
    { find . -maxdepth 1 -name '*.ts' -type f; find client models protocols providers transport -name '*.ts' -type f; } | while IFS= read -r source; do
        module=${source#./}
        printf 'package/dist/%s.js\npackage/dist/%s.d.ts\n' "${module%.ts}" "${module%.ts}"
    done
} | LC_ALL=C sort > "$work/expected"
diff -u "$work/expected" "$work/actual"
cp -R examples "$work/"
mkdir "$work/test" "$work/consumers"
cp -R test/integration test/stress "$work/test/"
cp -R "$repo/consumers/ts" "$work/consumers/"
cd "$work"
printf '%s\n' '{"private":true,"type":"module"}' >package.json
npm install --offline --no-audit --no-fund --ignore-scripts "./$archive"
# The examples validate with Zod, which the package itself never needs.
ln -s "$root/node_modules/zod" node_modules/zod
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

mkdir guides
sh "$repo/.github/ci/samples.sh" ts "$work/guides"
"$root/node_modules/.bin/tsc" --noEmit --strict --target esnext --module nodenext \
  --allowImportingTsExtensions --types node --typeRoots "$root/node_modules/@types" \
  guides/*.ts examples/*.ts consumers/ts/*.ts test/integration/*.ts test/stress/*.ts "$repo"/bench/ts/*.mts

for runtime in node bun; do
  "$runtime" --input-type=module -e 'import { begin, refresh, models, revoke } from "@arocomputer/ai/chatgpt"'
  "$runtime" --input-type=module -e 'import { budget, cost, discover, find, list, load, parse } from "@arocomputer/ai/models"'
  "$runtime" --input-type=module -e 'import { anthropic, chat, responses, retry } from "@arocomputer/ai/protocols"'
  "$runtime" --input-type=module -e 'import { begin } from "@arocomputer/ai/openrouter"'
  "$runtime" --input-type=module -e 'import { usage } from "@arocomputer/ai/opencode"'
  "$runtime" --input-type=module -e 'import { script } from "@arocomputer/ai/test"'
  test "$("$runtime" consumers/ts/catalog.ts)" = "org/small responses 8192"
  test "$("$runtime" consumers/ts/structured.ts)" = "4173"
  test "$("$runtime" consumers/ts/tools.ts)" = "Preview port 4173"
  test "$("$runtime" consumers/ts/stream.ts)" = 'Retrying after 503
Preview port 4173'
  test "$("$runtime" consumers/ts/retry.ts)" = "Ready 2"
  "$runtime" test/integration/http.ts
  "$runtime" test/integration/tools.ts
  echo "Verified $archive with $runtime"
done

if [ -n "$out" ]; then
  mkdir "$out"
  cp "$archive" "$out/"
fi
