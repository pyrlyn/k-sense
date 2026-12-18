---
title: Build
tags:
  - k-sense
  - guide
---

# Build

## Toolchain

- Go. [`cli/go.mod`](../cli/go.mod) declares `go 1.27`. The module has no external dependencies.
- Git LFS, only needed once model weights are uploaded. See [models/README](../models/README.md).

The repository has no `mise.toml`, no task runner and no lint configuration.

## Build the CLI

```
cd cli && go build -o k-sense .
```

The resulting binary `cli/k-sense` is ignored by git.

## Tests and CI

There are no tests and no CI workflows in the repository.

## Next

How to run the binary is in [[Usage]]. The code layout is in [[Modules]].
