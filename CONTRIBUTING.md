# Contributing to Aro AI

Use Node.js 24 or newer and Bun 1.4.5. From a clean checkout run

```sh
bun install --frozen-lockfile --ignore-scripts
npm run check
npm test
npm run verify
```

The first command installs development dependencies. The remaining commands
work offline. Verification packs the library, installs that tarball into a
temporary consumer, checks example types and runs the offline examples under
Node and Bun. With Go and Rust installed, run `npm run bridge` to compile and
run both callers. CI runs that check on Linux.

[AGENTS.md](AGENTS.md) maps the source tree. Keep runtime dependencies at zero
and preserve both public entry points. Keep application policy, credential
storage and tool execution in the caller.

## Protocol changes

Include a small synthetic case in [test/fixtures](test/fixtures/README.md)
when behavior should match across languages. Keep wire inputs and replay expectations portable.
Exercise runtime-specific behavior in TypeScript. Test at least one failure that could otherwise look
like a complete turn. Avoid account access, paid calls and private transcripts.

## Before release

Compare the package contents with the previous snapshot. Verify import paths,
declarations, LICENSE and NOTICE using `npm pack --dry-run`. Run the consumer
checks against the exact revision and record any compatibility changes in the
PR. Publishing is a separate maintainer decision. CI has read-only repository
access and does not publish packages.

For GitHub installs, build on a separate snapshot branch. Include the tested
`dist` and use `.gitattributes` there to limit archives to the files in the
npm tarball. Compare the extracted archive from codeload with the unpacked
tarball before pinning. Go walks `node_modules` during `go list ./...`, so a
source archive containing the Go bridge can break a consumer's build.
