# Probe a model

Check how a model handles a task before letting your application depend
on it. Use the [catalog](catalog.md) for declared capabilities and the
server’s model list for availability. A probe records what happened with
one model, protocol and server configuration.

## Run a check

Use the current source build and a [local server](providers.md#local-servers)
serving the alias `local`. Save the following as `check.mts`.

```ts
import { connect } from "@arocomputer/ai"

const ai = connect({ provider: "llama.cpp", model: "local", apiKey: "", timeout: 60_000 })
const checks = await ai.probe({
  streaming: true,
  tools: true,
  recovery: true,
  signal: AbortSignal.timeout(120_000),
})

for (const [name, result] of Object.entries(checks)) {
  console.log(name, result.status, result.reason, Math.round(result.elapsedMs))
}
```

Run `node check.mts` or `bun check.mts`. This example sends up to four
model turns. Creating a client sends none. Probes use synthetic inputs
and never execute tools or read your conversations. They use the client’s
credential, timeout and retry settings. Retries and credential renewal
can add requests. Hosted providers can charge for them.

## Choose what to measure

| Option | What a pass requires | Max turns |
| --- | --- | --- |
| `streaming: true` | Text deltas reconstruct the requested number and match the completed response. | 1 |
| `instructions: true` | Given two numbers, follow the system instruction to return just the first. | 1 |
| `structured: true` | Return precisely the requested integer field, without duplicate keys. | 1 |
| `tools: true` | Select the correct lookup from two tools and supply exactly the requested revision. | 1 |
| `multiTurn: true` | Request the correct lookup, then return the port supplied only in its result. | 2 |
| `recovery: true` | After a simulated stale revision error, retry the correct tool with the replacement revision. | 2 |
| `context: 512` | Recall the number before 512 filler words. Choose 1 to 16,384 words. | 1 |

Each check starts with fresh messages and a generated number. Tool checks
require a function call. They measure selection and arguments when a tool
is required. A successful JSON reply alone cannot prove schema enforcement
by the server. Context padding counts words. Check `inputTokens` to see
how many tokens the server actually reported.

## Read the result

- `pass` means the observed reply met the check.
- `fail` means a completion missed the requirement, was incomplete or
  violated the turn contract. Inspect `reason` before deciding what to do.
- `error` means the request could not establish the behavior. Check the
  endpoint, credentials and timeout. An HTTP status is included when available.

Omitted checks have no result. Aborting the caller’s signal stops the run
and rejects the promise. A check reports its turn count and elapsed
milliseconds. `firstTextMs` measures time from the start of that check to
the first text delta. Tool-only replies may have none. Input and output
counts are totals across the check when all turns reported usage.

## Compare models

Run the [local evaluation suite](../bench/README.md#evaluate-local-models)
to repeat the checks. Compare [measured results](../bench/results.md) for
specific builds. Validate your application separately on representative
inputs, including cases where the correct action is to do nothing.

In a [local run](../bench/results.md), Qwen3 8B passed all 21 checks
at the default settings, then missed the requested output format on a
longer recall check. Repeat at the input lengths your application uses.
The same 512 filler words produced 541 input tokens on Qwen3 4B and
1,069 on Ministral 3 3B, including each server's message formatting.
