> [!WARNING]
> **In development.** This project has no stable release yet.

<h1><picture><source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg"><img src="assets/logo.svg" width="32" height="32" align="absmiddle" alt=""></picture> K-sense</h1>

> **Status: idea / planned.** Nothing is trained yet. This repository holds the plan and a CLI that can build a dataset and compare two models; training is not written.

K-sense is a compact coding language model specialized for Kotlin. It is meant to be fine-tuned offline. The model does not rewrite its own weights at runtime: all weight changes happen in a separate training cycle.

The intended training result is a base model plus a LoRA adapter in a standard format (for example safetensors), served through a standard OpenAI-compatible endpoint (for example vLLM, llama.cpp, or Ollama), so any agent or framework can call it.

Base-model directories exist under `models/`, but the weight files have not been uploaded yet.

## Quick start

The CLI has three commands. `collect` reads the git history of local clones and writes a dataset. `eval` compares an adapter with its base model on a server that you start. `train` is a stub that prints a "not implemented yet" status. `collect` and `train` also check that the named model directory exists.

Run these from the repository root:

```
go build -C cli -o k-sense .
./cli/k-sense collect --repo ../my-kotlin-app
./cli/k-sense train --model qwen2.5-coder-7b
./cli/k-sense eval --benchmark ../benchmark.json --judge ../judge.sh
```

`collect` needs clones with their history. Its output is described in [Dataset](docs/Dataset.md). `eval` needs a server with both models, a benchmark and a program that checks an answer: see [Evaluation](docs/Evaluation.md).

Known model names are `qwen2.5-coder-7b` (default) and `deepseek-coder-v2-lite`. Every flag is listed in [Architecture: Go CLI](docs/README.md#8-go-cli).

## Documentation

- [Documentation home](docs/Home.md): map of all notes (the repository is an Obsidian vault).
- [Architecture](docs/README.md): goals, training stack, data plan, CLI flags and model storage.
- [models/](models/README.md): Git LFS layout for base-model weights.

## License

Not declared in this repository yet.
