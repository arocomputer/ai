# Benchmark results

One short tool turn per protocol, decoded with no network. Measured on
27 December 2026 on Linux x64, a 12th Gen Intel Core i9-12900KF. Use these for
scale only, and rerun on your own machine to compare.

| Client | Runtime | Responses | Chat Completions | Anthropic Messages |
| --- | --- | ---: | ---: | ---: |
| TypeScript | Bun 1.5.0 | 7.1 µs | 7.3 µs | 11.5 µs |
| Rust | Rust 1.100.0 | 7.7 µs | 6.0 µs | 10.6 µs |
| TypeScript | Node 26.15.1 | 12.8 µs | 11.3 µs | 18.2 µs |
| Go | Go 1.27.5 | 36.3 µs | 40.9 µs | 59.8 µs |

The Go client allocates about 13 to 19 KiB across 200 to 339 allocations a turn.
Most of its time here is the garbage collector, which runs often because the
benchmark keeps almost nothing alive: with `GOGC=off` a turn takes 10 to 15 µs.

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