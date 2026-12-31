---
title: Remaining work
tags:
  - k-sense
  - reference
---

# Remaining work

As of 2026-12-31 K-sense is an idea with a plan: the [[docs/README|architecture overview]] describes
the model and its training, and the CLI only parses flags. No data, weights or adapter exist, and
there is no release. The work below follows the order of the plan.

## P1: make the skeleton correct

- [ ] **Fix the CLI basics.** The README quick start fails as written, the `git lfs pull` hint is wrong
  outside the repository root, and ratios and extra arguments are not checked. Done when the quick
  start runs and bad input exits with code 2. Source: [[2026-12-27-review-notes]].

## P2: planned scope

- [ ] **Base-model weights.** Decide where they live: a 7B model is about 15 GB and Git LFS storage is
  limited. Done when `train` finds real weights by the documented steps.
  Source: [[docs/README#9. Model storage: Git LFS under `models/`|model storage]],
  [models/README](../models/README.md).
- [ ] **`collect`.** Build a dataset from change history with about 80% Kotlin and replayed older data.
  Done when a run writes a dataset that a person can review.
  Source: [[docs/README#5. Training data|training data]].
- [ ] **`train`.** Offline LoRA fine-tuning with Axolotl and Unsloth, EWC optional. Done when a run on a
  collected dataset writes a safetensors adapter. Depends on the weights and `collect`.
  Source: [[docs/README#3. Training stack: Axolotl, Unsloth, LoRA|training stack]].
- [ ] **`eval`.** Compare the adapter with its base model; publish it only with `--deploy`. Depends on
  `train`. Source: [[docs/README#7. Separate staleness detection and training|separate steps]].
- [ ] **License.** The repository declares none; choose one before weights or an adapter are published.
  Source: [README](../README.md).

## P3: polish

- [ ] **Test coverage in the quality gate.** SonarQube Cloud fails on `main` with 0% coverage of new code,
  because CI does not pass it a coverage report. Source: [ci.cue](../ci/cue/ci.cue),
  [sonar-project.properties](../sonar-project.properties).
- [ ] **Refresh the module and build notes.** [[Modules]] and [[Build]] say that there are no tests;
  [cli/models_test.go](../cli/models_test.go) exists.

## In progress

[#7](https://github.com/pyrlyn/k-sense/pull/7) adds only a compiled binary and needs a decision to
close it. Dependency updates are listed in [#14](https://github.com/pyrlyn/k-sense/issues/14).
