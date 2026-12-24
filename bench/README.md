# Benchmarks

Each client decodes the same short tool turn, once per protocol, with no
network. The bytes come from [the portable fixtures](../fixtures/turns.json), so
the three numbers measure the same work: read the stream, validate the turn and
return the reply with its tool call and usage.

| Run | What it does |
| --- | --- |
| `./x bench` | TypeScript, on Node and Bun: [decode.mts](ts/decode.mts), then [stream.mts](ts/stream.mts) |
| `./x bench go` | Go: [decode_test.go](go/decode_test.go) |
| `./x bench rust` | Rust: [decode.rs](rust/decode.rs), built for release |

[Results](results.md) has the numbers from one machine.

## Compare two revisions

Run on an idle machine with the same runtime and power settings. Timing doesn't
block pull requests.

- **Go.** Run `go test -run '^$' -bench Decode -count 10` in `bench/go` on each
  revision and compare with
  [benchstat](https://pkg.go.dev/golang.org/x/perf/cmd/benchstat).
- **TypeScript and Rust.** Run the command three times on each revision and
  compare the medians. Each run warms up for 2,000 turns and times 20,000.

## What stream.mts adds

[stream.mts](ts/stream.mts) measures a whole request over loopback HTTP, which
`decode` leaves out. After the first turn and 100 warm-up pairs, it alternates
request order over 1,000 pairs. Ai and a raw `fetch` send equivalent JSON. Raw
fetch drains the response as text. Ai decodes the events, assembles a reply and
reports usage. The difference between the two medians estimates the overhead of
that extra work. Import time excludes process startup. Investigate a median
difference above 1 ms.

For retained memory, see `./x stress` in
[contributing](../.github/CONTRIBUTING.md#check-an-upgrade).