# Ai releases

## Unreleased

A new look and a hands-on guide

### Improved

- Follow a preview server example from a [first request](docs/first.md) through tool calls and structured answers.
- [Choose a guide](docs/overview.md#choose-a-starting-point) for your setup, from an offline example to a local server.
- Use the new Ai wordmark. The package name stays `@arocomputer/ai`.

## v0.1.0 · 2026-12-17

First public [npm release](https://www.npmjs.com/package/@arocomputer/ai/v/0.1.0).

### New

- Stream one turn with Responses, Chat Completions or Anthropic Messages on Node.js and Bun.
- Validate proposed tool calls, distinguish incomplete outcomes and replay provider-specific history.
- Bound request and response sizes, cancel streaming and opt into retries.
- Parse structured results, inspect models.dev capabilities and estimate flat text-token costs.
- Use ChatGPT authorization helpers through the separate `@arocomputer/ai/chatgpt` entry point.
