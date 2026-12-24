# Ai roadmap

Ai provides building blocks for AI-powered software. The first is a
predictable model turn across providers and languages. An application
supplies its transcript, credential, tools and time budget. It receives text,
proposed calls, usage and a clear outcome. The application keeps the loop,
permission checks, persistence and interface.

## Available in [0.1.0](CHANGELOG.md)

- TypeScript clients for Responses, Chat Completions and Anthropic Messages.
- Stateless replay, opt-in retries, models.dev lookup and local ChatGPT
  authorization helpers. A retry stops once text has reached the caller.
- Bounded HTTP and SSE, explicit stop outcomes, validated tool batches,
  typed structured answers and per-attempt stats.
- Validated catalog fields, capability checks and flat text-token estimates
  that distinguish missing usage or prices from a free turn.
- [Portable fixtures](fixtures/README.md) for complete and truncated turns
  on all three protocols.
- A [Rust example](test/consumer/README.md#bridge) using Node over standard
  input and output. It demonstrates the process boundary only.

## Verification on dev

[Package checks](bench/README.md) exercise both public imports, HTTP
cancellation, retries and credential renewal. Compare the next tarball
with the registry release and run both application loops before changing
their pins. Application checks use temporary copies. The release remains
a separate owner decision.

## Next priorities

| Order | Work | How we know it works |
| --- | --- | --- |
| 1 | Install the public npm package in both applications | Check the registry tarball against the reviewed build and exercise an Ask tool round trip and a Diffuse read and finish loop on the registry dependency. |
| 2 | Verify release provenance | Evaluate trusted publishing with owner-controlled release authorization and confirm the published artifact matches the reviewed candidate. |
| 3 | Adopt the Go client in one application | Replace a Node or Bun worker with the native module in one real application. Compare operational cost and failure behavior before a Go 1.0. Go's 0.x releases come first, so applications can try it. |

A new protocol earns its place when an application needs a capability the
current three cannot express. Require a real use case, replay behavior,
cancellation, token accounting and an offline failure case. Keep account
storage, shell tools, vector databases and agent orchestration in applications.

## Language strategy

Keep TypeScript as the reference implementation. Maintain one set of synthetic
wire examples and expected outcomes. A Go module and Rust crate should expose
idiomatic APIs with the same behavior. Each can have its own version and release
schedule. Keep them in this repository while one maintainer owns the work.

**Go.** The [native module](go/README.md) covers what the TypeScript package
does: all three protocols, retries, streaming, structured answers, typed
tools, probes, the catalog, discovery and account sign-in. It uses only the
standard library. Both clients run the same [portable fixtures](fixtures/README.md)
for requests, streams, errors, structured answers and the catalog. It
releases on its own version, 0.x until an application runs on it. Before
adopting it in a review harness, compare end-to-end
reviews for replay fidelity, errors, startup, peak memory and cancellation.

**Rust.** The [native crate](rust/README.md) covers the same ground on Tokio:
all three protocols, retries, streaming, structured answers, typed tools,
probes, the catalog, discovery and account sign-in. It runs the same portable
fixtures, and dropping a future or a stream cancels its request. It is
unreleased, and its first release waits for an application to try it. Keep a
C ABI or WebAssembly distribution deferred until a host needs one.

Require the portable replay, cancellation, usage and failure cases before
calling a port compatible. A behavior change lands in every client with a
fixture that pins it. Applications own registration storage, secure storage
and the refresh lifecycle for provider sign-in in every language.
