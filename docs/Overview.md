---
title: Overview
tags:
  - k-sense
  - overview
---

# Overview

K-sense is a plan for a compact coding language model specialized for Kotlin. It is meant to be
produced by offline LoRA fine-tuning of an existing open coding model, and to be served through a
standard OpenAI-compatible endpoint so that any agent or framework can call it. The model is not
meant to change its own weights at runtime: all weight changes happen in a separate training
cycle. The reasoning behind each part of the plan is in the
[[docs/README|architecture overview]].

## Who it is for

People who want a small model that runs locally and knows Kotlin codebases well. The plan states
that it does not try to beat the large proprietary models that lead Kotlin benchmarks.

## Current state

> [!warning] Idea stage
> Work on the model has not started. Nothing has been trained or evaluated yet.

What exists today:

- The plan: [[docs/README|architecture overview]].
- A Go command line in [`cli/`](../cli). `collect` builds a dataset from the history of local
  clones: see [[Dataset]]. `eval` compares two models on a server: see [[Evaluation]]. `train`
  parses its flags and prints a "not implemented yet" line. `collect` and `train` also check the model directory. See [[Usage]].
- Two base-model directories under [`models/`](../models) that hold only a description each. The
  weight files have not been uploaded.
- The logo in [`brand/`](../brand).

What is planned, according to the architecture overview:

- `collect` with pull request descriptions and review comments. It reads commits only today.
- `train`: offline LoRA fine-tuning with Axolotl and Unsloth, with optional Elastic Weight
  Consolidation.
- `eval` with a chosen benchmark and a judge that isolates the code it runs.
- Base-model weights stored under `models/` with Git LFS.

## Related projects

The repository does not depend on any other pyrlyn project. The CLI uses only the Go standard
library.

## License

No license is declared in the repository.
