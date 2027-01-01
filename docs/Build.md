---
title: Build
tags:
  - k-sense
  - guide
---

# Build

## Toolchain

- Go. [`cli/go.mod`](../cli/go.mod) declares `go 1.27`. The module has no external dependencies.
- Git, which `collect` and its tests run.
- Git LFS, only needed once model weights are uploaded. See [models/README](../models/README.md).

The repository has no `mise.toml`, no task runner and no lint configuration.

## Build the CLI

```
cd cli && go build -o k-sense .
```

The resulting binary `cli/k-sense` is ignored by git.

## Tests and CI

`cd cli && go test ./...` runs the tests. They start the test binary as `k-sense` to check exit codes,
the commands of the README quick start and the `git lfs pull` hint. CI ([`.github/workflows/ci.yml`](../.github/workflows/ci.yml)) runs `go vet`,
then `go test` and `go build`, then the SonarQube Cloud scan with a Go coverage
profile. It runs on pushes to `main` and once per pull request, when it is opened or marked ready
for review; comment `/ci` on the pull request to run it again. The workflow files are generated from `ci/cue`: edit the CUE and run
`bash ci/cue/gen.sh`.

## Next

How to run the binary is in [[Usage]]. The code layout is in [[Modules]].
