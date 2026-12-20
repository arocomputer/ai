# Repository operations

## Pull requests

Open a branch from current `dev`. Resolve review conversations and update the
branch before squash merging. There is no minimum approval count so a single
maintainer can merge their own reviewed PR. Direct pushes, force pushes and
deleting the default branch are blocked. No actor has a configured bypass.
Aro's [tag policy](https://github.com/arocomputer/.github/blob/main/rulesets/tags.json) prevents updating or deleting release tags: `ts/v*`, `go/v*` and the earlier `v0.1.0`.
It permits creation, so verify the target commit first.

[CI](workflows/ci.yml) runs on every PR and push to dev. The required
`ci` job depends on `unit` on Linux and macOS, the Go client (`go`) on
Linux, macOS and Windows, the Rust example
(`e2e`), workflow and shell `lint`, and `audit`: a full-history secret scan and
known-vulnerability checks of the npm dependencies (`bun audit`) and the Go
client (`govulncheck`). It fails if a dependency fails, skips or is
cancelled. Keep it free of path filters. GitHub binds the check to the GitHub
Actions app. That binding alone cannot identify a particular workflow file.
Review workflow changes carefully.

## Live settings

Ai owns the [default branch policy](rulesets/dev.json) and inherits the
[release tag policy](https://github.com/arocomputer/.github/blob/main/rulesets/tags.json) from Aro, kept with Aro's other rulesets. Editing
JSON has no effect on GitHub. From a trusted checkout, an administrator can
compare the policy with its live ruleset without changing it.

```sh
sh .github/rulesets/check.sh
```

Review any diff against the live settings before changing them. When replacing
a required check, run its replacement successfully on a PR before changing the
rule. Keep the old check until the new one is required. Refresh open PRs based
on the old workflow after merging the CI change.

Keep the default workflow token read-only, disable Actions PR approvals and
require full SHA pins. Keep secret scanning, push protection, private reporting,
Dependabot alerts and security updates enabled. See [SECURITY.md](../SECURITY.md)
for private reports.

[Dependabot](dependabot.yml) checks weekly for updates. It groups Aro’s
shared actions together so all pins move to the same release in one PR.
Other workflows and Bun development dependencies have separate groups.
[Describe updates](workflows/updates.yml) lists each version change.

## Publishing guides

The [docs](workflows/docs.yml) workflow asks the site to sync when a push to
`dev` changes `docs/` or `CHANGELOG.md`. The site copies released sections
only; Unreleased notes stay here until they ship. The `Automations` environment
allows only `dev` and supplies the bot's `BOT_TOKEN` for the dispatch.
For a missed update, run **sync** in [the site repository](https://github.com/arocomputer/www/actions/workflows/sync.yml).

## Releases

A release is one workflow, [Release](workflows/release.yml), like every Aro
repository's (see [arocomputer/actions](https://github.com/arocomputer/actions/tree/main/release)).
The two clients release on their own. Each has its own version, its own tag
(`ts/vX.Y.Z` or `go/vX.Y.Z`) and its own sections in
[CHANGELOG.md](../CHANGELOG.md), headed by the whole tag.

1. Ask the owner which client and version to release. On GitHub, open Actions,
   **release**, **Run workflow**, choose the client and type the version, or run
   `gh workflow run release.yml -f client=go -f version=vX.Y.Z`. A pull request
   opens that moves that client's Unreleased notes under a dated heading, such
   as `## go/vX.Y.Z · DATE`. For TypeScript it also sets `package.json` to the
   version. Run it again with the same version to include later changes.
   The workflow puts a Go release between the two Unreleased headings. Move it
   below `## ts/Unreleased` on the pull request's branch, so the file stays
   newest first. Running the workflow again undoes that move.
2. The owner reviews and merges it. That is the release: once CI passes on dev,
   `thearobot` tags the commit from the `Automations` environment, and the tag
   starts the workflow again.
3. **For a `ts/` tag**, **verify** reruns the checks, confirms `package.json`
   matches the tag and builds the tarball with `bun run verify`, which tests it
   as a consumer would. A comment on the pull request then links the approval,
   and later says where to get the release or what failed. **publish** runs in
   the `Release` environment, which waits for the owner's approval. It attests
   the tarball, publishes the GitHub release with it and the changelog notes,
   then publishes the same file to npm by trusted publishing, under `next` for
   a pre-release (`vX.Y.Z-rc.1`). No npm token is stored, npm adds provenance,
   and the job checks that npm serves the same bytes. **install** then installs
   the version from npm on Linux and macOS and imports every entry point.
4. **For a `go/` tag**, **verify-go** checks the tag and runs the Go client's
   checks. **publish-go** publishes a GitHub release with the changelog notes
   and no files. **install-go** fetches the version as `aro.computer/ai` and
   builds its packages, which puts it in Go's module proxy. Nothing waits for
   approval: a Go release is its tag, and anyone can fetch it once it exists.
   Merging the pull request is the only gate.

Go's `v0.1.0` can't be used. Go's module proxy and checksum database cached
it from a `go/v0.1.0` tag that was pushed by mistake and deleted, so that
version will always mean that commit. Start Go at `v0.1.1` or later.

A failed run is safe to rerun: publishing stops if npm already serves the same
bytes. Never move or delete a release tag; fix forward with a new version.

## Check a package before release

[Compare the two tarballs](../bench/README.md#compare-releases) before
adopting a new version in Ask or Diffuse. The release's tarball is on its GitHub
release. For a registry copy, compare `npm view @arocomputer/ai@VERSION dist.integrity`
with `sha512-` followed by the base64 output of
`openssl dgst -sha512 -binary FILE.tgz | openssl base64 -A`.
The integrity value identifies bytes. To check the build attestations, run
`gh attestation verify FILE.tgz -R arocomputer/ai`, or `npm audit signatures`
in a clean project with that registry version installed.

Only the publish job can reach npm. Its trust is set in two places, both by
the owner: npm's trusted publisher for `@arocomputer/ai` names
`arocomputer/ai`, `release.yml` and the `Release` environment, and that GitHub
environment requires the owner's review and allows only `ts/v*` tags.
