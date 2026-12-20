# Ai docs

Build a TypeScript app that answers questions about a preview server.
Start with a scripted reply if you don't have an API key. If you already
have a project, pick the task you need.

- [What is Ai?](overview.md) — See how your app and the model work together.
- [Install Ai](install.md) — Add the package on Bun or Node.js and check the import.
- [Get your first reply](first.md) — Run an offline example or stream a live reply.

## Build with Ai

- [Connect a provider](providers.md) — Choose a hosted API or a local server.
- [Connect an account](accounts.md) — Check plan access, usage and billing.
- [Stream a reply](stream.md) — Display provisional text and handle cancellation.
- [Continue a conversation](usage.md) — Send the context a follow-up question needs.
- [Call a tool](tools.md) — Let the model ask your app for the current port.
- [Validate JSON](structured.md) — Extract a port number from a log and reject invalid values.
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
- [Go client](../go/README.md) — Use the same turn from Go, without Node.js.
