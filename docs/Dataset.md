---
title: Dataset
tags:
  - k-sense
  - reference
---

# Dataset

`k-sense collect` turns the git history of local clones into a dataset for training. A person can
read it before any GPU time is spent.

```
k-sense collect --repo ../app --repo ../library --out data/dataset
```

Clone with the full history: a shallow clone has only its last commits. `--out` must be a new or
an empty directory. The same commits and flags always give the same files.

## Files

| File | Content |
| --- | --- |
| `samples.jsonl` | One sample per line, as JSON, in the order for training. |
| `dataset.json` | The flags, the sources with their licenses, the mix, and how many changes were left out and why. It is written last, so a directory without it is an interrupted run. |

To read one sample: `sed -n 1p data/dataset/samples.jsonl | jq -r .message,.diff`.

## Samples

A sample is what one commit did to one source file.

| Field | Meaning |
| --- | --- |
| `id` | Source, short commit hash and path. |
| `role` | `fresh` or `replay`, see below. |
| `kind` | `change`, `test` for a test file, or `fix` for a file changed together with a test by a commit whose first line says it is a fix. |
| `language` | From the file extension, for example `kotlin` for `.kt` and `.kts`. |
| `source`, `commit`, `date`, `path` | Where it comes from. |
| `message` | The commit message, without `Signed-off-by:` and similar lines, and with email addresses replaced. |
| `diff` | The hunks of a unified diff. |
| `tests` | For a `fix`: the path and diff of each test the commit changed. |

A `fix` is a guess from the history. Git does not record that the test failed before the commit.

Merges are skipped, because their changes are in the commits they merge. So is a commit without a
parent: it adds the whole tree, and the plan is to learn from changes.

## Fresh, replay and stale

The newest commit of the source decides, not today's date.

1. A change is **stale** when less than half of the lines it added are still in the same file at
   the newest commit. Indentation and empty lines do not count. Later commits replaced it, so it is
   left out.
2. Of the others, a change is **fresh** when it is at most `--fresh-days` older than the newest
   commit.
3. An older one is **replay**: old, and still valid.

Changes to a file that was renamed or removed later count as stale.

## Mix

`--kotlin-ratio` and `--replay` set four shares: fresh Kotlin, replayed Kotlin, and the same two for
other languages. With the defaults of 0.8 and 0.2 they are 64%, 16%, 16% and 4%. `collect` takes the
largest number of samples that has these shares, the newest first, up to `--limit`. It orders them
so that each stretch of the file has about the same shares, and so does each batch when training
reads the file in order.

When a part with a share has no samples at all, the mix cannot be made. `collect` then fails, says
which part is empty and writes nothing.

## Left out

`dataset.json` counts these under `left_out`.

| Reason | Meaning |
| --- | --- |
| `stale` | See above. |
| `secret` | The path, message, diff or tests match the shape of a private key, an access token, a password in a URL, or a literal value given to a name such as `password`. The whole sample is left out. |
| `too_large` | The diff and its tests have more than 32 KiB. |
| `only_removes` | The change adds no line. |
| `no_message` | The commit has no message. |
| `not_utf8` | The text is not UTF-8. |

The check for secrets knows common shapes only. Look through the samples before you share them. Names of
people inside code and messages stay as they are.

## Sources and licenses

For every source `dataset.json` has the address of its remote, without user and password, the commit
it was read at, and its license: the file, its SHA-256 and an SPDX identifier. The identifier comes
from phrases in the license file. It is `unknown` when there is no such file or the text is not a
known one, and `collect` prints a warning. Whether the license allows training is for a person to
decide.

## Not included yet

Pull request descriptions and review comments are not part of the git history, so they are not in
the dataset.
