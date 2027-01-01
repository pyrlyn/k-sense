# K-sense: Architecture Overview

> **Status: idea / planned.** Only the plan and a CLI exist. Of its commands, `collect` and `eval` work.

This document explains each component of K-sense: what it does and why it is there. The [README](../README.md) is the project page; this is the architecture reference.

## 1. Project goal

**What:** A compact LLM for code, specialized in Kotlin. It is produced by offline fine-tuning of an existing open coding model.

**Why:** Top Kotlin results today come from large proprietary models used through agents. Claude Opus 4.7 and GPT 5.5 lead the [JetBrains Kotlin Benchmark](https://kotlinlang.org/benchmark/). K-sense does not try to beat them. It aims for a small model that runs locally and knows Kotlin codebases well. The model never rewrites itself at runtime: all weight changes happen in a separate, controlled training cycle, which keeps behaviour reproducible and reviewable.

## 2. Base models

**What:**
- **Primary:** Qwen 2.5 Coder 7B.
- **Lighter alternative:** DeepSeek Coder V2 Lite, a mixture-of-experts model with 16B total and 2.4B active parameters.

**Why:** Starting from a strong open coding model is far cheaper than training from scratch. In the Qwen 2.5 Coder technical report (Alibaba, 2024), Qwen 2.5 Coder 7B beats DeepSeek Coder V2 Lite on most coding benchmarks: HumanEval, MBPP, BigCodeBench, LiveCodeBench, Aider and CRUXEval. That makes it the default. DeepSeek Coder V2 Lite stays as an option for lower inference cost.

## 3. Training stack: Axolotl, Unsloth, LoRA

**What:**
- **Axolotl:** config-driven fine-tuning pipelines.
- **Unsloth:** fast, memory-efficient training kernels. Axolotl 0.22.0 has no setting for the `unsloth` package. It has LoRA kernels of its own, made after Unsloth's, and the config turns those on.
- **LoRA adapters:** small trainable weight deltas on top of the frozen base model.

**Why:** Axolotl gives reproducible, declarative training configs, and Unsloth makes 7B-class fine-tuning feasible on modest hardware. LoRA keeps the base weights untouched, so every training run produces a separate adapter. Rollback means switching back to a previous adapter or disabling it. Several adapters can be compared side by side.

## 4. Replay and EWC

**What:**
- **Replay:** every training batch mixes fresh data with chunks of older data.
- **Elastic Weight Consolidation (EWC):** an optional regularizer. It penalizes large changes to weights that were important for earlier tasks.

**Why:** Replay is the main mechanism for overwriting stale knowledge. Fresh examples replace outdated patterns, such as deprecated APIs or old library versions. The replayed older data keeps still-valid knowledge from being lost, so the model avoids catastrophic forgetting. EWC is an extra safety net, used when replay alone is not enough. It is not implemented: Axolotl 0.22.0 has no setting for it, so it needs a plugin.

## 5. Training data

**What:** The model learns from the history of changes, not from whole repositories:
- diffs;
- commit messages;
- pull request descriptions;
- tests that failed and were later fixed;
- review comments.

Target mix: roughly **80% Kotlin, 20% other languages** such as JavaScript and Rust.

**Why:** Change history shows how code evolves and why: what was wrong, how it was fixed, and what reviewers expect. Whole-repo dumps mostly repeat static code the base model has already seen. The 20% share of other languages keeps general coding skills and cross-language context, for example Kotlin/JS or native interop, instead of narrowing the model too far.

## 6. Agent-agnostic design

**What:** The output is a standalone artifact: base weights plus a LoRA adapter in standard formats such as safetensors. It is served through a standard model endpoint, for example an OpenAI-compatible API via vLLM, llama.cpp or Ollama.

**Why:** The model is not tied to a single agent or framework. Any agent that can call a standard endpoint, or load standard weights, can use it. Swapping agents or upgrading the model never forces changes on the other side.

## 7. Separate staleness detection and training

**What:** Data collection and fine-tuning are separate commands, never combined in one step:
1. **collect** detects stale vs fresh data and builds a dataset with replay chunks. The rule and the format are in [[Dataset]].
2. **train** runs offline LoRA fine-tuning on an already collected dataset. See [[Training]].
3. **eval** compares the adapter with its base model and optionally publishes it. See [[Evaluation]].

**Why:** Decoupling lets each step be run, repeated, inspected and rolled back on its own. A dataset can be reviewed before any GPU time is spent. Training can be re-run on the same dataset with different settings. A bad collection run never silently turns into a bad model.

## 8. Go CLI

**What:** A minimal CLI in `cli/`, with the commands `collect`, `train` and `eval`. `train` leaves the training itself to Axolotl, and `--ewc` is not implemented yet. Flags below are taken from `cli/main.go`. `collect` and `train` resolve the model directory and report missing weights or LFS pointers. `train` stops without weights, except in a dry run.

```
k-sense collect --repo ../my-kotlin-app    # detect stale/fresh data, build dataset with replay
k-sense train   --model qwen2.5-coder-7b   # offline LoRA fine-tuning (optional --ewc)
k-sense eval    [--deploy]                 # evaluate the adapter; --deploy publishes it
```

| Command | Flag | Default | Meaning |
| --- | --- | --- | --- |
| `collect` | `--out` | `data/dataset` | output dataset directory |
| `collect` | `--repo` | none, required | local clone to read the history of; repeat it for more |
| `collect` | `--kotlin-ratio` | `0.8` | share of Kotlin samples, 0 to 1 |
| `collect` | `--replay` | `0.2` | share of old (replay) data per batch, 0 to 1 |
| `collect` | `--fresh-days` | `365` | a change is fresh up to this many days before the newest commit |
| `collect` | `--limit` | `0` | largest number of samples, 0 for no limit |
| `collect`, `train` | `--model` | `qwen2.5-coder-7b` | model name under `models/` (`deepseek-coder-v2-lite` is the other known name) |
| `collect`, `train` | `--models-dir` | `models` | LFS-tracked models directory |
| `train` | `--data` | `data/dataset` | collected dataset directory |
| `train` | `--out` | `out/adapter` | output adapter directory, see [[Training]] |
| `train` | `--dry-run` | off | write the training data and the config, and train nothing |
| `train` | `--axolotl` | `axolotl` | the Axolotl program |
| `train` | `--ewc` | off | enable Elastic Weight Consolidation; not implemented yet, so it fails |
| `eval` | `--adapter` | `out/adapter` | LoRA adapter directory |
| `eval` | `--benchmark` | none, required | JSON file with the tasks |
| `eval` | `--judge` | none, required | program that runs the tests of a task on an answer |
| `eval` | `--endpoint` | `http://localhost:8000/v1` | OpenAI-compatible server with both models |
| `eval` | `--base` | `qwen2.5-coder-7b` | name the server gives the base model |
| `eval` | `--tuned` | `k-sense` | name the server gives the base model with the adapter |
| `eval` | `--out` | `out/eval.json` | result file |
| `eval` | `--deploy` | off | publish the adapter when it is better at Kotlin and no worse elsewhere |
| `eval` | `--publish-to` | `out/published` | directory for `--deploy` |

Build it with `cd cli && go build -o k-sense .`

**Why Go:** It builds into a single static binary with no runtime dependency, and it compiles fast. That makes it easy to ship to any machine that does collection or training. The scope stays deliberately small: the CLI orchestrates the steps, while the heavy lifting stays in the training stack.

## 9. Model storage: Git LFS under `models/`

**What:**
- Base model weights live in `models/qwen2.5-coder-7b/` and `models/deepseek-coder-v2-lite/`.
- They are tracked with Git LFS. `.gitattributes` routes `*.safetensors`, `*.bin`, `*.gguf` and `*.pt` under `models/` through LFS.
- Cloning with `git lfs` installed pulls the weights. A clone made without LFS can fetch them with `git lfs pull`.
- `collect` and `train` resolve the model from the local `models/<name>` path. `collect` warns when only LFS pointers are present, and `train` stops.

**Why:** Weights are versioned together with the code that uses them, so a commit always identifies the exact model files. Large binaries stay out of regular git objects, which keeps the repository history small. The weights themselves have not been uploaded yet. Note that GitHub LFS storage quotas are limited, and a 7B model is about 15 GB.
