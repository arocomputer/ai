#!/bin/sh
# Compare the installed entry points of two trusted tarballs using Node resolution.
set -eu
if [ "$#" -ne 2 ]; then
  echo "Usage: sh test/integration/api.sh released.tgz proposed.tgz" >&2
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
import * as old from "released"
import * as next from "proposed"
import * as auth from "released/chatgpt"
import * as login from "proposed/chatgpt"
import assert from "node:assert/strict"

const client: typeof old = next
const signIn: typeof auth = login
type Accepts<T, U extends T> = U
type Compatible = Accepts<
  [next.Connection, next.Request, next.Endpoint, next.RetryPolicy, next.ToolSpec, next.Message,
   next.Model, next.Catalog, next.Provider, next.Protocol, next.Key, next.Limits, next.Call,
   next.Usage, next.Native, next.Diagnostics, next.Outcome, next.Response, login.Account, login.Attempt],
  [old.Connection, old.Request, old.Endpoint, old.RetryPolicy, old.ToolSpec, old.Message,
   old.Model, old.Catalog, old.Provider, old.Protocol, old.Key, old.Limits, old.Call,
   old.Usage, old.Native, old.Diagnostics, old.Outcome, old.Response, auth.Account, auth.Attempt]
>

for (const [before, after] of [[old, client], [auth, signIn]]) {
  assert.deepEqual(Object.keys(before).filter(name => !Object.hasOwn(after, name)), [])
  console.log("Preserved", Object.keys(before).length, "runtime exports")
}
TS
"$root/node_modules/.bin/tsc" --strict --noEmit --target esnext --module nodenext \
  --types node --typeRoots "$root/node_modules/@types" compare.mts
node compare.mts
