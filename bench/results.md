# Local model results

On 18 December 2026 we ran [the evaluation suite](README.md#evaluate-local-models)
against four local models. Each check ran three times with fresh numbers,
using one client per model. Across 108 turns, 79 of 84 checks passed,
five returned different text than requested and none had a request error.

| Model | Stream | Instructions | JSON | Tool selection | Replay | Recovery | Recall |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Qwen3 4B Instruct 2507 | 3/3 | 0/3 | 3/3 | 3/3 | 3/3 | 3/3 | 3/3 |
| Qwen3 8B | 3/3 | 3/3 | 3/3 | 3/3 | 3/3 | 3/3 | 3/3 |
| Ministral 3 3B Instruct 2512 | 3/3 | 2/3 | 3/3 | 3/3 | 3/3 | 3/3 | 3/3 |
| Qwen3 Coder 30B A3B Instruct | 3/3 | 3/3 | 3/3 | 3/3 | 2/3 | 3/3 | 3/3 |

The instruction check requires just the first number. The replay check
requires just the port from a tool result. Extra prose counts as a miss,
even when the answer contains the number. Three samples provide limited
evidence. A successful tool call here does not establish review quality,
support for every schema or behavior on another protocol.

## Recall at different lengths

We ran the same recall probe once more per model with 32 filler words
and once with 2,048. These eight extra turns are separate from the totals
above. Cells show passes over attempts and reported input tokens.

| Model | 32 words | 512 words | 2,048 words |
| --- | --- | --- | --- |
| Qwen3 4B | 1/1 · 61 | 3/3 · 541 | 1/1 · 2,077 |
| Qwen3 8B | 1/1 · 65 | 3/3 · 545 | 0/1 · 2,081 |
| Ministral 3 3B | 1/1 · 589 | 3/3 · 1,069 | 1/1 · 2,605 |
| Qwen3 Coder 30B | 1/1 · 61 | 3/3 · 541 | 1/1 · 2,077 |

Qwen3 8B returned 223 tokens on the single-number task at the longest
setting. This single miss cannot establish a context limit. For
real inputs, budget using the deployment’s tokenizer and include framing
overhead. Run `await ai.probe({ context: 2048 })` to repeat that check.

## Measurements

| Model | First text (ms) | Tool turn (ms) | Output tokens/s | Client peak (MiB) |
| --- | ---: | ---: | ---: | ---: |
| Qwen3 4B | 115 | 1,504 | 11.72 | 97.7 |
| Qwen3 8B | 247 | 2,601 | 6.58 | 104.3 |
| Ministral 3 3B | 178 | 1,498 | 10.19 | 101.7 |
| Qwen3 Coder 30B | 368 | 3,338 | 5.51 | 91.7 |

First text is the median time to the first text delta in the streaming
check. Tool turn is median duration of the selection check. Throughput
divides all reported output tokens by total check time including prompt
processing and transport. Peak RSS covers the Node client process only.
Other workloads shared the CPU, including a separate review during the
Coder run. Measure on your own machine before setting deadlines.

## Reproduce

We used Node 26.15.0 on Linux x64, an Intel i9-12900KF and
[llama.cpp b13435](https://github.com/ggml-org/llama.cpp/releases/tag/b13435)
with one slot, seven CPU threads, Chat Completions and the model’s chat
template. The server advertised the requested alias on `/v1/models`.
Use the GGUF file from each pinned snapshot.

- [Qwen3 4B](https://huggingface.co/unsloth/Qwen3-4B-Instruct-2507-GGUF/tree/a06e946bb6b655725eafa393f4a9745d460374c9) Q4_K_M
- [Qwen3 8B](https://huggingface.co/unsloth/Qwen3-8B-GGUF/tree/a6adef130ffb23ddaf1a62fec9dced968c9bc482) Q4_K_M
- [Ministral 3 3B](https://huggingface.co/unsloth/Ministral-3-3B-Instruct-2512-GGUF/tree/7564922f37fa5bbb62b87f09a55c12f1f91d7a6a) Q4_K_M
- [Qwen3 Coder 30B](https://huggingface.co/unsloth/Qwen3-Coder-30B-A3B-Instruct-GGUF/tree/b17cb02dd882d5b6ab62fc777ad2995f19668350) UD-IQ3_XXS

```sh
llama-server -m /path/to/model.gguf --alias local -c 8192 -np 1 -t 7 \
  --host 127.0.0.1 --port 8080 --no-webui --seed 1 --temp 0 --reasoning off
```

In a second terminal, run `MODEL=local npm run --silent evaluate -- llama.cpp`.
Review the JSON even when the command returns a nonzero status. The
generation seed is fixed. Probe inputs change on every run.
