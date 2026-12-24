#!/bin/sh
# Compare every entry point of two trusted tarballs using Node resolution.
set -eu
if [ "$#" -ne 2 ]; then
  echo "Usage: sh ts/test/integration/api.sh released.tgz proposed.tgz" >&2
  exit 2
fi
root=$(pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/node_modules/released" "$work/node_modules/proposed"
tar -xzf "$1" --strip-components=1 -C "$work/node_modules/released"
tar -xzf "$2" --strip-components=1 -C "$work/node_modules/proposed"
cd "$work"
cat > compare.mts <<'TS'
import type * as old from "released"
import type * as next from "proposed"
import type * as oldModels from "released/models"
import type * as nextModels from "proposed/models"
import assert from "node:assert/strict"

type Accepts<T, U extends T> = U
// Every function a released caller imports must still accept the same use.
type Functions = Accepts<
  [typeof import("released"), typeof import("released/models"), typeof import("released/protocols"),
   typeof import("released/openrouter"), typeof import("released/opencode"), typeof import("released/test"),
   typeof import("released/chatgpt")],
  [typeof import("proposed"), typeof import("proposed/models"), typeof import("proposed/protocols"),
   typeof import("proposed/openrouter"), typeof import("proposed/opencode"), typeof import("proposed/test"),
   typeof import("proposed/chatgpt")]
>
// Every value a released caller builds must still be accepted.
type Inputs = Accepts<
  [next.Options, next.Turn, next.Request, next.Endpoint, next.Tool, next.Message, next.Choice, next.Key,
   next.Limits, nextModels.Requirements, nextModels.TokenNeed],
  [old.Options, old.Turn, old.Request, old.Endpoint, old.Tool, old.Message, old.Choice, old.Key,
   old.Limits, oldModels.Requirements, oldModels.TokenNeed]
>
export type Compatible = [Functions, Inputs]

for (const topic of ["", "/models", "/protocols", "/openrouter", "/opencode", "/test", "/chatgpt"]) {
  const before = Object.keys(await import("released" + topic))
  const after = await import("proposed" + topic)
  assert.deepEqual(before.filter((name) => !Object.hasOwn(after, name)), [])
  console.log("Preserved", before.length, "runtime exports in", topic || "/")
}
TS
"$root/node_modules/.bin/tsc" --strict --noEmit --target esnext --module nodenext \
  --types node --typeRoots "$root/node_modules/@types" compare.mts
node compare.mts