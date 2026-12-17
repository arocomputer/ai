#!/bin/sh
# Require the selected release to match the reviewed package and successful main push.
set -eu
fail() { echo "release: $*" >&2; exit 1; }
[ "$#" -eq 2 ] || fail 'expected a version and full commit SHA'
version=$1
commit=$2
case "$version" in *[!0-9A-Za-z.-]*|'') fail 'invalid package version' ;; esac
[ "$version" = "$(node -p "require('./package.json').version")" ] || fail 'package version mismatch'
[ "$commit" = "$(git rev-parse HEAD)" ] || fail 'checkout commit mismatch'
[ "$commit" = "$(gh api repos/arocomputer/ai/commits/main --jq .sha)" ] || fail 'main has moved'
awk -v tag="v$version" '
    /^## / { active = ($2 == tag); if (active) count++; next }
    active && /^- [^[:space:]]/ { notes = 1 }
    END { exit !(count == 1 && notes) }
' CHANGELOG.md || fail 'expected one release section with notes'
result=$(gh run list --repo arocomputer/ai --workflow ci.yml --branch main --event push \
    --commit "$commit" --limit 1 --json conclusion --jq '.[0].conclusion')
[ "$result" = success ] || fail 'main CI for this commit has not passed'
code=$(curl -sS -o /dev/null -w '%{http_code}' "https://registry.npmjs.org/@arocomputer%2fai/$version")
[ "$code" = 404 ] || fail "expected an unpublished version, registry returned $code"
