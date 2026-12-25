# Benchmark results

One short tool turn per protocol, decoded with no network. Measured on
24 December 2026 on Linux x64, a 12th Gen Intel Core i9-12900KF. Use these for
scale only, and rerun on your own machine to compare.

| Client | Runtime | Responses | Chat Completions | Anthropic Messages |
| --- | --- | ---: | ---: | ---: |
| TypeScript | Bun 1.5.0 | 7.7 µs | 7.8 µs | 12.4 µs |
| Rust | Rust 1.100.0 | 10.1 µs | 7.4 µs | 13.9 µs |
| TypeScript | Node 26.15.1 | 13.9 µs | 12.0 µs | 19.7 µs |
| Go | Go 1.27.5 | 41.4 µs | 43.7 µs | 65.1 µs |

The Go client allocates about 14 to 21 KiB across 203 to 367 allocations a turn.
Most of its time here is the garbage collector, which runs often because the
benchmark keeps almost nothing alive: with `GOGC=off` a turn takes 14 to 22 µs.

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