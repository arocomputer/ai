# Ai docs

Build AI-powered software in TypeScript, Go or Rust. Every guide shows all three.
Start at the top if you're new, or pick the task you need.

- [What is Ai?](overview.md) — See what it does and how the three clients compare.
- [Install Ai](install.md) — Add it to a TypeScript, Go or Rust project.
- [Get your first reply](first.md) — Run it offline, then stream a live reply.

## Build with Ai

- [Connect a provider](providers.md) — Choose a hosted API or a local server.
- [Connect an account](accounts.md) — Check plan access, usage and billing.
- [Stream a reply](stream.md) — Display provisional text and handle cancellation.
- [Continue a conversation](usage.md) — Send the context a follow-up question needs.
- [Call a tool](tools.md) — Let the model ask your app for information.
- [Validate JSON](structured.md) — Turn an answer into a value and reject invalid ones.
- [Add ChatGPT sign-in](chatgpt.md) — Connect a user's account to an eligible local app.

## Reliability and cost

- [Probe a model](evaluate.md) — Measure tool use, recovery, streaming and instruction following.
- [Check models and costs](catalog.md) — Check tool support and estimate the price of a reply.
- [Set limits and retries](limits.md) — Cancel slow requests and avoid replaying text.
- [Test without a model](testing.md) — Script the replies your tests need.
- [Troubleshoot a request](errors.md) — Diagnose missing text, rejected calls and invalid JSON.

## Reference

- [Client reference](reference.md) — Look up settings, message types and reply fields.
- [Move to the short names](migrate.md) — Update code written for 0.1.1.
- [Go packages](https://pkg.go.dev/aro.computer/ai) — Every exported Go type and function.
- [Rust crate](https://docs.rs/aroai/latest/ai/) — Every public Rust item.
