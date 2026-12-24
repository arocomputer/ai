# Verify an Ai build

Use the pinned Bun version and Node 24+. Run
`bun install --frozen-lockfile --ignore-scripts` and `bun run build` in
your checkout before running individual scripts.

## Exercise the package

`bun run verify` installs the local tarball in a temporary project. The
[HTTP check](../test/integration/http.ts) runs 128 turns in groups of 32
on both Node and Bun. It interleaves HTTP 429 retries, HTTP 401 key renewals,
cancellation after text, and successful replies split inside a UTF-8 character.
It checks request identity, token counts, output and attempt counts.
It also checks that the server sees every cancelled response close.

The [tool replay check](../test/integration/tools.ts) adds 96 synthetic
compiler results in batches of four. It checks that every result reaches
the server in order, compares reported request bytes with the HTTP body
and repeats the final request at its exact byte limit and one byte below.
Both checks use loopback without provider accounts.

## Measure performance

- `bun run bench` runs [stream.ts](stream.ts) on Node and Bun. After the
  first turn and 100 warm-up pairs, it alternates request order over
  1,000 pairs. Both clients send equivalent JSON over loopback. Raw fetch
  drains the response as text. Ai decodes the events, assembles a reply
  and reports usage. The difference between the two medians estimates
  the overhead of that extra work. Import time excludes process startup.
- `bun run stress` runs [turns.ts](../test/stress/turns.ts) on Node.
  It warms up for 1,000 turns and samples 10,000 more, resetting the
  transcript every 100 turns. For a longer run use `bun run stress 50000`.
  Compare the heap after garbage collection, process RSS, active timers
  and TCP socket handles. The client and server share a process. Pooled
  sockets can remain open while idle.

Run on an idle machine with the same runtime and power settings when
comparing revisions. Investigate a median difference above 1 ms or
continued growth across repeated samples. The stress check fails if more
than two extra timers or socket handles remain. Timing and memory
measurements don't block pull requests.

### Initial measurements

The table shows sample times in milliseconds for short turns on Linux x64.
Rerun on the same host for comparisons.

| Runtime | Import | First turn | Fetch median | Ai median | Ai p95 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Node 24.24.0 | 4.49 | 13.21 | 0.138 | 0.169 | 0.294 |
| Node 26.15.0 | 4.33 | 13.04 | 0.128 | 0.160 | 0.304 |
| Bun 1.4.5 | 2.17 | 5.21 | 0.023 | 0.040 | 0.066 |

On Node 24, 50,000 measured turns increased the sampled heap from 14.39
to 14.94 MiB. RSS grew from 167.32 to 245.67 MiB in the first 10,000
turns and reached 246.56 MiB at 50,000. The final sample had zero timers
and two socket handles, matching the warm baseline.

## Check the Go client

With Go installed, use `bun run go` to run race tests on the
[portable fixtures](../fixtures/README.md). The script also builds
[a small application](../test/consumer/go/main.go) in a separate module
and runs one offline tool turn. The application imports Ai from this
checkout to check that the package compiles outside its own module.

- `go test -run '^$' -fuzz FuzzStream -fuzztime 60s` in `go/` feeds arbitrary
  response bytes to all three decoders. A turn must fail with a typed error
  or be complete. Plain `go test` replays the seeds and any saved failures.
- `go test -run '^$' -bench Complete -count 10` measures decoding one short
  tool turn per protocol without a network. Compare two revisions with
  [benchstat](https://pkg.go.dev/golang.org/x/perf/cmd/benchstat). On Linux
  x64 with Go 1.26 a turn took about 40 µs and 60 KiB across 260 to 400
  allocations. Use that for scale only.

## Check the Rust client

With Rust installed, use `bun run rust` to run the tests on the
[portable fixtures](../fixtures/README.md) with every feature and with none.
The script packages the crate, then builds
[a small application](../test/consumer/rust/main.rs) and every Rust sample in
the guides against that package from a separate crate, and runs one offline
tool turn. `cargo test` in `rust/` also damages each protocol's stream in 400
reproducible ways. A turn
must fail with a typed error or be complete.

## Compare releases

Use trusted source trees and tarballs. The following commands build a
local archive and download the published version to separate directories.
They do not publish or update package pins.

```sh
work=$(mktemp -d)
mkdir "$work/released" "$work/proposed"
npm pack @arocomputer/ai@latest --ignore-scripts --pack-destination "$work/released"
npm pack --pack-destination "$work/proposed"
sh test/integration/api.sh "$work/released/"*.tgz "$work/proposed/"*.tgz
sh test/integration/apps.sh "$work/proposed/"*.tgz ../ask ../diffuse
```

[api.sh](../test/integration/api.sh) checks the runtime exports of every entry
point, assignability of the public functions and the main input types. It needs a
released package with the current names, so it can't compare against 0.1.1 or
earlier. Type compatibility alone cannot prove identical behavior.

[apps.sh](../test/integration/apps.sh) reads the local `origin/HEAD`
reference of each trusted repository. Fetch those refs first. The script
extracts both into temporary directories, installs locked dependencies
and substitutes the supplied archive. It runs Ask's provider and agent
loop tests on Node and Bun, rebuilds Diffuse's embedded worker, and runs
the Go Responses worker tests. It requires Go, Bun, Node and Git. Initial
dependency installation can use the network. Repeat with the released
archive to separate existing failures from regressions.

## Check model accounting

[provider.ts](provider.ts) sends one coding question and checks the
assembled text and usage against a separate reading of the SSE frames.
It expects one JSON value per data line and fails if usage is missing.
The counts include cached tokens. This check cannot verify a provider invoice.

With a local server supporting the corresponding routes, set `MODEL` and
`AI_PORT`. The default port is 11434. Use a locally installed model for
offline work.

```sh
node bench/provider.ts chat
node bench/provider.ts responses
node bench/provider.ts messages
```

These commands use the generic `custom` provider. For [llama.cpp](../docs/providers.md#local-servers),
add `--llama` to select its preset on any of the three routes. It defaults
to port 8080 unless you set `AI_PORT`. Check named selection on Responses
with `MODEL=local node bench/provider.ts responses --llama --named`.

Add `--suite` to check streaming, two synthetic port lookups, a follow-up
using both results and a structured JSON answer. The model may request
the tools together or one at a time. The check makes four or five requests
and reports elapsed milliseconds and usage for each. Use `--named` in
place of `--suite` to require each function by name in a separate turn.
Servers can support required calls while rejecting named selection.
The check validates the structured answer. It can't prove that the server
enforced the schema during generation.

Hosted checks are manual, can incur charges and require `--live`. Set
the selected provider's key and model in your environment outside the
repository. Run only the selected command.

| Provider | Key variable | Command |
| --- | --- | --- |
| OpenAI | `OPENAI_API_KEY` | `node bench/provider.ts openai --live` |
| Anthropic | `ANTHROPIC_API_KEY` | `node bench/provider.ts anthropic --live` |
| Gemini | `GEMINI_API_KEY` | `node bench/provider.ts google --live` |
| OpenRouter | `OPENROUTER_API_KEY` | `node bench/provider.ts openrouter --live` |
| OpenCode Go | `OPENCODE_API_KEY` | `node bench/provider.ts opencode-go --live` |

To run the extended checks on a hosted provider, append `--suite` or
`--named` to its command and keep `--live`. Use a model that supports the
requested features. The checks stop at the first failed step.

Never add provider keys to CI, test data or shell commands saved in history.

## Evaluate local models

Start a loopback server with a locally installed model. A local gateway can
still forward requests elsewhere, so verify its upstream settings first.
Run from the checkout with the pinned tools.

```sh
MODEL=local bun run --silent evaluate llama.cpp > results.json
MODEL=other AI_PORT=1234 REPEATS=5 PROTOCOL=chat bun run --silent evaluate custom > other.json
```

The CLI accepts only `llama.cpp`, which defaults to port 8080, and
`custom`, which requires a port. It sends no key. Choose `chat`,
`responses` or `anthropic`.

Each repetition runs the [seven probes](../docs/evaluate.md) in order
with a 90-second turn timeout and no retries. Choose 1 to 10 repetitions.
The default is 3. Allow up to nine model turns per repetition.
Set `CONTEXT_WORDS` to compare retrieval at different lengths. The default
is 512 words and the maximum is 16,384.

Standard output is JSON. Progress goes to stderr. Any failed or inconclusive
check sets a nonzero exit status. Retain the JSON in either case. Compare
failures separately from errors and record server version, template, model
revision and quantization alongside the run. The process peak RSS includes
the runtime and excludes the model server. See [sample results](results.md).
