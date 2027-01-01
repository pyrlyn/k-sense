---
title: Training
tags:
  - k-sense
  - reference
---

# Training

`k-sense train` makes a LoRA adapter from a dataset that `collect` wrote: see [[Dataset]]. The
training itself is done by [Axolotl](https://github.com/axolotl-ai-cloud/axolotl), which has to be
installed beside it.

```
k-sense train --data data/dataset --out out/adapter --dry-run
k-sense train --data data/dataset --out out/other
```

A run needs the base-model weights, Axolotl and a GPU. `--dry-run` needs none of them. It writes the
training data and the config, so a person can read both before any GPU time is spent.

> [!warning] Not tried on a GPU
> The weights are not in the repository yet. Only the steps around Axolotl have been tested.

## What a run does

1. It refuses a dataset that is not complete, and an `--out` that is not empty.
2. It writes the training data and the config to `--out`. A dry run ends here.
3. It takes the SHA-256 of every file of the base model. This reads all the weights.
4. It starts `axolotl train` offline: nothing is downloaded and no usage data is sent.
5. It checks that the result is a LoRA adapter in safetensors, and that no file of the base model
   changed.
6. It writes the record. A directory without one holds no finished adapter.

Every run has its own directory, so a bad run can be deleted without touching another one.

## Files

| File in `--out` | Content |
| --- | --- |
| `train.jsonl` | One conversation per sample, in the order of the dataset. |
| `axolotl.yml` | The config of the run. |
| `adapter_config.json`, `adapter_model.safetensors` | The adapter, in the PEFT layout. |
| `train.json` | The record: the SHA-256 of every file of the base model, of the samples, of the config and of the adapter, the manifest of the dataset, and the Axolotl version. |

Axolotl leaves more files there, such as its checkpoints. `eval --deploy` copies the record with the
adapter: see [[Evaluation]].

## Conversations

The model learns to answer with the diff of a sample.

| Role | Text |
| --- | --- |
| `user` | `Change <path>.`, the commit message and, for a `fix`, the diff of each test. |
| `assistant` | The diff. Only this part counts for the loss. |

The chat template is the one of the base model's tokenizer.

## Config

The numbers, such as the rank 16 and the learning rate 0.0002, come from Axolotl's own example for
one GPU, `examples/llama-3/lora-1b-kernels.yml` in version 0.22.0. They are a starting point: nobody
has tried them on this data. The list of layers fits Qwen 2.5 Coder; DeepSeek Coder V2 Lite names
some of its attention layers differently, so check `lora_target_modules` before a run with it.

Three settings are not from there. `shuffle_merged_datasets: false`, `curriculum_sampling: true` and
`sample_packing: false` keep the order of the dataset, in which fresh and replay samples alternate.

A conversation longer than `sequence_len` is left out by Axolotl, which reports how many.

To train with other values, edit the config of a dry run and start `axolotl train` yourself. That run
gets no record.

## Not implemented

`--ewc` fails. Axolotl has no setting for Elastic Weight Consolidation, so it needs a plugin for it.
