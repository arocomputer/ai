#!/bin/sh
# Decide which clients a change calls for checking. Reads the changed paths on
# standard input, one per line, and prints ts=, go= and rust= as true or false,
# in the form GITHUB_OUTPUT takes. CI skips the jobs of a client marked false.
#
# A client is checked when its own code, consumer, benchmark or check script
# changes. The fixtures and the guides' samples belong to all three. Other
# prose and the skills call for TypeScript alone, whose tests check their links
# and front matter. Repository settings that no check reads call for none. Any
# other path calls
# for all three, so a path this script doesn't know is never skipped: add a new
# folder here only once it's clear which checks read it.
set -eu
ts=false go=false rust=false
while IFS= read -r path; do
    case "$path" in
        # samples.sh compiles the code blocks in these for every client.
        README.md | ts/README.md | go/README.md | rust/README.md | docs/*.md)
            ts=true go=true rust=true ;;
        ts/* | consumers/ts/* | bench/ts/* | .github/ci/ts.sh) ts=true ;;
        go/* | consumers/go/* | bench/go/* | .github/ci/go.sh) go=true ;;
        rust/* | consumers/rust/* | bench/rust/* | .github/ci/rust.sh | .github/ci/crate.sh) rust=true ;;
        .github/workflows/ci.yml) ts=true go=true rust=true ;;
        # ts/test/rules.test.ts reads every Markdown file and the skills.
        *.md | .opencode/*) ts=true ;;
        # Read by no client's checks. The lint job covers workflows and rulesets.
        .github/ISSUE_TEMPLATE/* | .github/brand/* | .github/CODEOWNERS) ;;
        .github/labels.json | .github/dependabot.yml | .github/rulesets/* | .github/workflows/*) ;;
        .githooks/*) ;;
        *) ts=true go=true rust=true ;;
    esac
done
printf 'ts=%s\ngo=%s\nrust=%s\n' "$ts" "$go" "$rust"