---
title: Modules
tags:
  - k-sense
  - module
---

# Modules

The repository has one code module, the CLI, and two data directories.

## cli

Path: [`cli/`](../cli). Go module `github.com/pyrlyn/k-sense/cli`, package `main`, no
dependencies outside the standard library. `collect` runs the `git` command and `train` runs `axolotl`.

| File | Role |
| --- | --- |
| [`cli/main.go`](../cli/main.go) | Entry point. `main` dispatches on the first argument to `runCollect`, `runTrain` or `runEval`. Each of them defines its own flag set. |
| [`cli/collect.go`](../cli/collect.go) | The dataset of `collect`: what becomes a sample, its role, the mix and the files. |
| [`cli/history.go`](../cli/history.go) | Reads commits and files through `git`. Refuses a `git` in a directory that every user can write to. |
| [`cli/secrets.go`](../cli/secrets.go) | The shapes of credentials that keep a sample out. |
| [`cli/license.go`](../cli/license.go) | Names the license of a source from its license file. |
| [`cli/train.go`](../cli/train.go) | A run of `train`: the dataset check, the conversations, the Axolotl config, the start of Axolotl and the record. |
| [`cli/eval.go`](../cli/eval.go) | The comparison of `eval`: the benchmark, the server, the judge, the scores, and the adapter that `--deploy` publishes. |
| [`cli/models.go`](../cli/models.go) | Model lookup. `knownModels` lists the accepted model names, `defaultModel` is `qwen2.5-coder-7b`. `resolveModel` returns the model path and whether real weight files are present. `modelStatus` wraps it and prints a warning when they are not; `fetchHint` builds the command in it. |

`resolveModel` treats a file as a weight file when its name ends in `.safetensors`, `.bin`,
`.gguf` or `.pt`. A weight file that starts with the Git LFS pointer header
(`version https://git-lfs.github.com/spec/v1`) counts as not present, and so does a directory
with no weight files. The command behaviour is described in [[Usage]].

[`cli/models_test.go`](../cli/models_test.go) tests the model lookup and
[`cli/main_test.go`](../cli/main_test.go) the command line as a whole: exit codes, the README quick
start and the hint for missing weights. [`cli/collect_test.go`](../cli/collect_test.go) runs `collect`
on small repositories with a made-up history, [`cli/train_test.go`](../cli/train_test.go) runs `train`
with a shell script in place of Axolotl, and [`cli/eval_test.go`](../cli/eval_test.go) runs
`eval` against a made-up server.

## models

Path: [`models/`](../models). One directory per base model: `qwen2.5-coder-7b/` (primary) and
`deepseek-coder-v2-lite/` (lighter alternative). Each holds only a `README.md` with the source
link; the weights have not been uploaded. [`.gitattributes`](../.gitattributes) routes
`*.safetensors`, `*.bin`, `*.gguf` and `*.pt` files under `models/` through Git LFS. The
directory names match the keys of `knownModels` in the CLI. See
[models/README](../models/README.md).

## brand

Path: [`brand/`](../brand). The K-sense logo as SVG sources (`logo.svg`, `logo-dark.svg`,
`logo-mono.svg`, `icon.svg`, `favicon.svg`), PNG exports in `brand/png/` and a preview sheet.
[brand/README](../brand/README.md) lists the files, colours and usage rules. The root README uses
`brand/logo.svg` and `brand/logo-dark.svg`.
