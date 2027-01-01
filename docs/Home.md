---
title: K-sense documentation
tags:
  - k-sense
  - moc
---

# K-sense documentation

K-sense is a planned compact coding language model specialized for Kotlin. The repository
currently holds the plan, a Go CLI that can build a dataset and start the training, and the logo. Start with [[Overview]].

## Understand the project

- [[Overview]]: what K-sense is, who it is for and what exists today.
- [[docs/README|Architecture overview]]: goals, base models, training stack, data plan, the
  separate collect / train / eval steps and model storage, each with its reasoning.
- [[remaining-work]]: what is left to do, by priority.

## Work with the code

- [[Modules]]: the directories of the repository and what each one holds.
- [[Build]]: toolchain and how to build the CLI.
- [[Dataset]]: what `collect` writes, how samples are chosen and what is left out.
- [[Training]]: what `train` needs, what it writes and what it checks.
- [[Evaluation]]: what `eval` needs, what it measures and when `--deploy` publishes.
- [[Usage]]: CLI commands, flags, exit codes and how the model directory is resolved.

## Root files

- [README](../README.md): project page and quick start.
- [models/README](../models/README.md): Git LFS layout for base-model weights.
- [brand/README](../brand/README.md): logo files, colours and usage rules.

## Review notes

- [[2026-12-27-review-notes|Review notes (Dec 27)]]: remarks from the review of Dec 27, 2026.
