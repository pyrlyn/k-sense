---
title: Usage
tags:
  - k-sense
  - guide
---

# Usage

`collect` builds a dataset, `train` makes an adapter from it with Axolotl, and `eval` compares an
adapter with its base model. No training has run yet, so there is no adapter of K-sense to evaluate. Build the binary first: see [[Build]].

## Commands

```
k-sense collect [flags]
k-sense train   [flags]
k-sense eval    [flags]
k-sense help
```

`-h` and `--help` work the same as `help`. The table of all flags and their defaults is in the
[[docs/README#8. Go CLI|architecture overview]].

| Command | What it does today |
| --- | --- |
| `collect` | Resolves the model directory, reads the history of every `--repo` and writes the dataset to `--out`. See [[Dataset]]. |
| `train` | Resolves the model directory, checks the dataset in `--data`, writes the training data and the config to `--out` and starts Axolotl. `--dry-run` stops before Axolotl. See [[Training]]. |
| `eval` | Gives the tasks of `--benchmark` to both models on `--endpoint`, lets `--judge` check the answers and writes the scores to `--out`. `--deploy` publishes a better adapter. It does not look at the model directory. See [[Evaluation]]. |

## Model directory

`collect` and `train` look for the model in `<--models-dir>/<--model>`. `--models-dir` defaults
to `models`, relative to the current directory, and `--model` accepts `qwen2.5-coder-7b`
(default) or `deepseek-coder-v2-lite`.

> [!note] Run from the repository root
> With the default `--models-dir`, the command must run from the repository root, for example
> `./cli/k-sense collect`. From inside `cli/`, pass `--models-dir ../models`; otherwise the
> command fails because `models/qwen2.5-coder-7b` is not found there.

When the directory exists but holds no weight files, or holds Git LFS pointers instead of real
files, `collect` and `train --dry-run` print a warning on standard error with the `git lfs pull`
command to run and then continue. `train` without `--dry-run` stops with the same hint. The pattern in that command is relative to the repository root, as Git LFS expects,
whatever `--models-dir` says; from outside the repository the command gets a `git -C <root>`. This
is the normal output today, because the weights have not been uploaded:

```
$ ./cli/k-sense train --dry-run
warning: no weights in models/qwen2.5-coder-7b; run `git lfs pull --include "models/qwen2.5-coder-7b/**"`
train: dry run, 240 samples and the config are in out/adapter; nothing was trained
```

## Exit codes

| Code | When |
| --- | --- |
| 0 | The command ran, or help was printed. |
| 1 | The model name is unknown, or the model directory does not exist or cannot be read. `collect` cannot read a source, cannot make the mix, or `--out` is not empty. `train` finds no weights or no complete dataset, `--out` is not empty, Axolotl fails, its result is not a safetensors LoRA adapter, the base model changed, or `--ewc` is given. `eval` cannot read the benchmark or the adapter, the server or the judge fails, `--publish-to` is not empty, or `--deploy` refuses the adapter. |
| 2 | No command was given, or the command is unknown. The usage text is printed on standard error. An invalid flag, a `--kotlin-ratio` or `--replay` outside 0 to 1, a negative `--fresh-days` or `--limit`, `collect` without `--repo`, `eval` without `--benchmark` or `--judge`, and any argument after the flags also exit with 2. |

## Serving the model

The plan is to serve the base model plus a LoRA adapter through a standard OpenAI-compatible
endpoint. Nothing in the repository starts a server yet; [[Evaluation#Server]] shows one that `eval`
can use. See [[docs/README#6. Agent-agnostic design|agent-agnostic design]].
