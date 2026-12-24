# Probe a model

A probe tests a task with one model, protocol and server configuration.
Use the [catalog](catalog.md) for declared capabilities and the server's
model list for availability.

## Run a check

Start a [local server](providers.md#local-servers) with the alias `local`,
then save this as `check.mts`, `main.go` or `src/main.rs`.

```ts
import { connect } from "@arocomputer/ai"

const ai = connect("llama.cpp/local", { key: "", timeout: 60_000 })
const checks = await ai.probe({
  streaming: true,
  tools: true,
  recovery: true,
  signal: AbortSignal.timeout(120_000),
})

for (const [name, result] of Object.entries(checks)) {
  console.log(name, result.status, result.reason, Math.round(result.elapsed))
}
```

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"aro.computer/ai"
)

func main() {
	client, err := ai.Connect("llama.cpp/local", ai.Options{Timeout: ai.Timeout{Total: time.Minute}})
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	checks, err := client.Probe(ctx, ai.ProbeOptions{Streaming: true, Tools: true, Recovery: true})
	if err != nil {
		log.Fatal(err)
	}
	for name, result := range checks {
		fmt.Println(name, result.Status, result.Reason, result.Elapsed)
	}
}
```

```rs
use std::time::Duration;

use ai::{Options, ProbeOptions, Timeout, connect};

#[tokio::main]
async fn main() -> Result<(), ai::Error> {
    let options = Options {
        timeout: Timeout::total(Duration::from_secs(60)),
        ..Default::default()
    };
    let client = connect("llama.cpp/local", options)?;

    let checks = ProbeOptions {
        streaming: true,
        tools: true,
        recovery: true,
        ..Default::default()
    };
    for (name, result) in client.probe(checks).await? {
        println!(
            "{name:?} {:?} {:?} {:?}",
            result.status, result.reason, result.elapsed
        );
    }
    Ok(())
}
```

Run `node check.mts`, `bun check.mts`, `go run .` or `cargo run`. This example sends up to four
model turns. Creating a client sends none. Probes use synthetic inputs
and never execute tools or read your conversations. They use the client's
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
require a function call and test the model's choice of tool and arguments.
A valid JSON reply alone can't prove that the server enforced the schema.
Context padding counts words. Check `input` for the token count
the server reported.

## Read the result

- `pass` means the observed reply met the check.
- `fail` means a completion missed the requirement, was incomplete or
  violated the turn contract. Inspect `reason` before deciding what to do.
- `error` means the request could not establish the behavior. Check the
  endpoint, credentials and timeout. An HTTP status is included when available.

Omitted checks have no result. Cancelling the signal or context stops the run
with an error. In Rust, drop the future. A check reports its turn count and elapsed time. `firstText` measures time from the start of that check to
the first text delta. Tool-only replies may have none. Input and output
counts are totals across the check when all turns reported usage.

## Compare models

Run the [local evaluation suite](../ts/examples/README.md#evaluate-local-models)
to repeat the checks. Compare [measured results](../ts/examples/results.md) for
specific builds. Validate your application separately on representative
inputs, including cases where the correct action is to do nothing.

In a [local run](../ts/examples/results.md), Qwen3 8B passed all 21 checks
at the default settings, then missed the requested output format on a
longer recall check. Repeat at the input lengths your application uses.
The same 512 filler words produced 541 input tokens on Qwen3 4B and
1,069 on Ministral 3 3B, including each server's message formatting.
