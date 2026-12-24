---
name: release
description: Use when changing Ai's changelog or preparing a release, or when asked which client or version to release.
---

# Releasing Ai

Read the Releases section of `AGENTS.md`, `.github/operations.md` and the current `CHANGELOG.md` before editing.

## Changelog

- Record user-visible changes under `## ts/Unreleased`, `## go/Unreleased` or `## rust/Unreleased`, using `### New`, `### Improved` or `### Fixed`. A change to several clients gets a line in each.
- A large release opens with `### Highlights`: up to four items, each `**Short title.** One or two sentences.`, not repeated in the lists below.
- Keep a bullet to one sentence where you can. Give it at most one link, at its end, and only when the reader needs the page to act. Link each page once per release.
- Start a breaking change with `**Breaking:**`. Leave out empty headings and keep the Unreleased sections above released versions.

## Release

Ask the owner which client and exact version to release and wait for their answer. Never choose a number, infer a bump or apply a version schedule. Running the release workflow only opens a pull request; merging that pull request is the release. Only run the workflow, merge its pull request, push a tag or approve the Release environment when the owner authorizes it for that exact version. Never publish to npm or crates.io from a machine. The Rust crate stays at `0.0.0` in the repository: the release workflow sets the tag's version.
