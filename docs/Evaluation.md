---
title: Evaluation
tags:
  - k-sense
  - reference
---

# Evaluation

`k-sense eval` gives the same tasks to the base model and to the adapter, counts what each of them
solves, and can publish the adapter when it did better.

```
k-sense eval --benchmark tasks.json --judge ./judge.sh --deploy
```

It needs three things that this repository does not hold: a server with both models, a benchmark,
and a judge.

> [!warning] The judge runs code that a model wrote
> `eval` does not isolate it. Let the judge run it in a container or a virtual machine.

## Server

`--endpoint` is an OpenAI-compatible server, `http://localhost:8000/v1` by default. It serves the
base model under the name in `--base` and the same model with the adapter under the name in
`--tuned`. vLLM does both in one process:

```
vllm serve models/qwen2.5-coder-7b --served-model-name qwen2.5-coder-7b \
  --enable-lora --lora-modules k-sense=out/adapter
```

`eval` cannot see which files the server loaded. Start it with the directory in `--adapter`.

Each task is one user message with the temperature 0.

## Benchmark

Which benchmark to use is not decided. `--benchmark` takes any, as a JSON file:

```json
{
  "name": "my-benchmark",
  "version": "1.0",
  "tasks": [
    { "id": "sum", "language": "kotlin", "prompt": "Write ...", "tests": "..." },
    { "id": "sum-rs", "language": "rust", "prompt": "Write ...", "tests": "..." }
  ]
}
```

It needs tasks in Kotlin, and tasks in other languages that show whether general coding skill was
kept. The models see the prompt only.

## Judge

`--judge` is a program. For every answer it runs in a new directory with two files, and its argument
is the language of the task.

| File | Content |
| --- | --- |
| `answer` | The first fenced code block of the model's reply, or the whole reply when it has none. |
| `tests` | The `tests` of the task, unchanged. |

It exits with 0 when the tests pass and with 1 when they do not. Any other code means that the judge
itself failed. An answer that takes more than five minutes does not pass.

## Result

`--out` gets the result, `out/eval.json` by default: the name, the version and the SHA-256 of the
benchmark, the two model names, the SHA-256 of the adapter's weights, the scores for Kotlin and for
the other languages, and what each model did with each task.

When the server or the judge fails, `eval` stops and writes no result.

## Deploy

`--deploy` publishes the adapter after the evaluation, when both are true:

1. The adapter solved more Kotlin tasks than the base model.
2. It solved no fewer tasks in the other languages.

Otherwise the command fails and publishes nothing. A difference of one task counts, so a small
benchmark says little.

Publishing copies `adapter_config.json` and `adapter_model.safetensors` to `--publish-to`, with the
result as `eval.json` and the record `train.json` when `train` made the adapter: see [[Training]]. This is the PEFT layout, which vLLM loads as it is. `eval` checks the adapter
before it asks the first question. Nothing is uploaded.
