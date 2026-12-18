# Repository operations

## Pull requests

Open a branch from current `main`. Resolve review conversations and update the
branch before squash merging. There is no minimum approval count so a single
maintainer can merge their own reviewed PR. Direct pushes, force pushes and
deleting the default branch are blocked. No actor has a configured bypass.
The [tag policy](rulesets/tags.json) prevents updating or deleting `v*` tags.
It permits creation, so verify the target commit first.

[CI](workflows/ci.yml) runs on every PR and push to main. The required
`ai-ci` job depends on both runtime matrix entries, workflow and shell lint,
and a full-history secret scan. It fails if a dependency fails, skips or is
cancelled. Keep it free of path filters. GitHub binds the check to the GitHub
Actions app. That binding alone cannot identify a particular workflow file.
Review workflow changes carefully.

## Live settings

Ai owns the [default branch policy](rulesets/main.json) and inherits the
[release tag policy](rulesets/tags.json) from Aro. Editing JSON has no
effect on GitHub. From a trusted checkout, an administrator can compare
both policies with their live rulesets without changing them.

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

[Publish docs](workflows/docs.yml) asks the site to sync when a push to
`main` changes `docs/` or `CHANGELOG.md`. The `Automations` environment
allows only `main` and supplies the bot's `BOT_TOKEN` for the dispatch.
For a missed update, run **Sync docs** in [the site repository](https://github.com/arocomputer/www/actions/workflows/sync.yml).

## Releases

1. Ask the owner which version to prepare. Use the exact approved number in
   `package.json` and move the pending notes under a dated `## vX.Y.Z · YYYY-MM-DD`
   heading in [CHANGELOG.md](../CHANGELOG.md), keeping `## Unreleased` above it.
   Open a release PR and let the owner merge it.
2. Wait for the push CI run on the merged main commit. For an authorized
   candidate, open **Actions → Release candidate → Run workflow** on `main`.
   Supply the approved npm version without a leading `v` and the full commit SHA.
   The [workflow](workflows/candidate.yml) checks main, CI, release notes and
   npm availability, then runs the tests and verifies the actual tarball.
   It cannot publish, tag or create a GitHub release.
3. Download the candidate artifact from that run within seven days. In the
   extracted directory run `sha256sum -c SHA256SUMS`, compare `COMMIT` with
   the reviewed SHA and check `notes.md` against that version's changelog
   section. Inspect the tarball with `npm publish --dry-run
   --ignore-scripts ./arocomputer-ai-X.Y.Z.tgz`. Replace X.Y.Z with the approved
   version. Stop if the version, SHA or digest differs.
4. Only with owner authorization for that version and distribution tag,
   publish the same file with `npm publish --ignore-scripts --access public
   --tag TAG ./arocomputer-ai-X.Y.Z.tgz`. Complete npm approval in the browser.
   Keep tokens and one-time codes out of chat, logs and repository files.
5. Check the distribution tag and integrity with `npm view`. In an empty
   directory run `npm pack @arocomputer/ai@X.Y.Z --ignore-scripts` and
   compare the downloaded archive with the candidate using `cmp`. Confirm a
   clean install imports both entry points. Registry propagation may take time.
   Never republish just because the first lookup failed.
6. If the owner requested a Git tag or GitHub release, point `vX.Y.Z` at the
   verified commit and use its changelog section. Never move an existing tag.

## Check a package before release

[Compare the two tarballs](../bench/README.md#compare-releases) before
adopting a new version in Ask or Diffuse. Use the candidate artifact
after an approved candidate build. Preserve its checksums through owner
review. For a registry copy, compare `npm view @arocomputer/ai@VERSION dist.integrity`
with `sha512-` followed by the base64 output of
`openssl dgst -sha512 -binary FILE.tgz | openssl base64 -A`.
The integrity value identifies bytes. To check for a build attestation,
inspect `npm view @arocomputer/ai@VERSION dist.attestations` and run
`npm audit signatures` in a clean project with that registry version installed.

The current candidate workflow cannot publish. If adopting
[npm trusted publishing](https://docs.npmjs.com/trusted-publishers/),
bind the exact repository, workflow filename and protected release
environment in npm. Require owner approval of the artifact before
granting a separate GitHub-hosted publishing job `id-token: write`.
Use a supported npm CLI, verify the reviewed digest and publish the
same archive with scripts disabled. Keep the candidate job read-only
and verify provenance after publication. This would require a separate
workflow and owner configuration.
