# Aro AI roadmap

Aro AI should make a single model turn predictable across providers and
languages. An application supplies its transcript, credential, tools and time
budget. It receives text, proposed calls, usage and a clear outcome. The
application keeps the loop, permission checks, persistence and interface.

## Available in this checkout

- TypeScript clients for Responses, Chat Completions and Anthropic Messages.
- Stateless replay, opt-in retries, models.dev lookup and local ChatGPT
  authorization helpers. A retry stops once text has reached the caller.
- Bounded HTTP and SSE, explicit stop outcomes, validated tool batches,
  typed structured answers and per-attempt diagnostics.
- Validated catalog fields, capability checks and flat text-token estimates
  that distinguish missing usage or prices from a free turn.
- [Portable fixtures](test/fixtures/README.md) for complete and truncated turns
  on all three protocols. The TypeScript implementation runs them today.
- [Go and Rust examples](examples/README.md#rust-and-go) using Node over
  standard input and output. These demonstrate the process boundary only.

## Next priorities

| Order | Work | How we know it works |
| --- | --- | --- |
| 1 | Make the first npm install routine | Verify both entry points and declarations from the exact release tarball. Publish with provenance once registry ownership and publishing permissions are in place. Check the registry integrity against the tested artifact. |
| 2 | Verify both applications on the same package | Run an Ask tool round trip and a Diffuse read and finish loop. Exercise cancellation, refusals and interrupted turns before upgrading either pin. |
| 3 | Pilot a native client | Start with one real application, one protocol and the same fixture files. Compare operational cost and failure behavior before adding a second implementation. |

A new protocol earns its place when an application needs a capability the
current three cannot express. Require a real use case, replay behavior,
cancellation, token accounting and an offline failure case. Keep account
storage, shell tools, vector databases and agent orchestration in applications.

## Language strategy

Keep TypeScript as the reference implementation. Maintain one set of synthetic
wire examples and expected outcomes. A Go module and Rust crate should expose
idiomatic APIs with the same behavior. Each can have its own version and release
schedule. Keep them in this repository while one maintainer owns the work.

**Go first if a native client is needed.** A Go application already owns a
review loop and uses a separate runtime for Responses. Prototype that single
protocol with `context.Context` cancellation and an injected HTTP client.
Compare the [OpenAI Go SDK](https://github.com/openai/openai-go) and the
[Anthropic Go SDK](https://github.com/anthropics/anthropic-sdk-go) against the
fixtures before writing another event parser. Measure cold startup, peak
memory and cancellation latency for one review and a multi-turn session.
Proceed when removing the runtime dependency solves a deployment problem or
brings a measured improvement without losing replay or error fidelity.

**Rust when there is a Rust consumer.** Validate the same fixtures through an
async client and evaluate [async-openai](https://github.com/64bit/async-openai)
for Responses. Test dropping a stream, preserving raw arguments and propagating
errors before selecting a runtime for the public API. Keep a C ABI or WebAssembly
distribution deferred until a host needs one.

Require the portable replay, cancellation, usage and failure cases before
calling a port compatible. Keep provider sign-in in TypeScript until another
client can own its registration, secure storage and refresh lifecycle.
