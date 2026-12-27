---
title: Review notes (Dec 27)
tags:
  - k-sense
  - research
---

# Review notes (Dec 27)

Remarks from a review of the whole repository (Go CLI, docs, model layout) at `main` on 2026-12-27. None of them is a bug in the code; they are things worth deciding. `go vet` and `go test` pass.

## README quick start fails as written

[README.md](../../README.md) lines 16-17 build the binary inside `cli/` and then run `./k-sense collect --model qwen2.5-coder-7b` from there. With the default `--models-dir models`, that looks for `cli/models/qwen2.5-coder-7b`, which does not exist, so the command exits 1. [[Usage#Model directory]] already says to run from the repository root or pass `--models-dir ../models`.

Suggestion: change the quick start to `go build -o k-sense ./cli` from the root and `./k-sense collect`, or add `--models-dir ../models` to the example.

## The `git lfs pull` hint is wrong when the models directory is not repository-relative

[cli/models.go](../../cli/models.go) line 79 prints `git lfs pull --include "<path>/**"` with the path exactly as resolved from `--models-dir`. `git lfs pull --include` takes patterns relative to the repository root, so with `--models-dir ../models` (the form [[Usage]] recommends from `cli/`) or an absolute path the printed command matches nothing.

Suggestion: print the pattern relative to the repository root (for example `models/<name>/**`), or say that the pattern is relative to the root.

## Ratios are not range-checked, and extra arguments are ignored

[cli/main.go](../../cli/main.go) lines 49-50 accept any float for `--kotlin-ratio` and `--replay` (negative or above 1), and every command ignores positional arguments after the flags (`k-sense collect qwen2.5-coder-7b` runs with the default model without a word).

Suggestion: before `collect` does real work, reject ratios outside 0..1 and any positional argument with exit code 2, matching the documented "invalid flags exit with 2".
