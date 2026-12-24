# Benchmark results

One short tool turn per protocol, decoded with no network. Measured on
24 December 2026 on Linux x64, a 12th Gen Intel Core i9-12900KF. Use these for
scale only, and rerun on your own machine to compare.

| Client | Runtime | Responses | Chat Completions | Anthropic Messages |
| --- | --- | ---: | ---: | ---: |
| TypeScript | Bun 1.5.0 | 7.7 µs | 7.8 µs | 12.4 µs |
| Rust | Rust 1.100.0 | 10.1 µs | 7.4 µs | 13.9 µs |
| TypeScript | Node 26.15.1 | 13.9 µs | 12.0 µs | 19.7 µs |
| Go | Go 1.27.5 | 116.1 µs | 128.3 µs | 176.3 µs |

The Go client allocates about 59 to 70 KiB across 276 to 491 allocations a turn.
It is about ten times slower than the others here, and nobody has looked into
why yet.

## A whole request over loopback

[stream.mts](ts/stream.mts) on Linux x64, in milliseconds.

| Runtime | Import | First turn | Fetch median | Ai median | Ai p95 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Node 24.24.0 | 4.49 | 13.21 | 0.138 | 0.169 | 0.294 |
| Node 26.15.0 | 4.33 | 13.04 | 0.128 | 0.160 | 0.304 |
| Bun 1.4.5 | 2.17 | 5.21 | 0.023 | 0.040 | 0.066 |

On Node 24, 50,000 measured turns increased the sampled heap from 14.39
to 14.94 MiB. RSS grew from 167.32 to 245.67 MiB in the first 10,000
turns and reached 246.56 MiB at 50,000. The final sample had zero timers
and two socket handles, matching the warm baseline.