package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	trainingFile  = "train.jsonl"
	axolotlConfig = "axolotl.yml"
	recordFile    = "train.json"
	recordFormat  = 1
)

type trainOptions struct {
	data, base, model, out, axolotl string
	dryRun                          bool
}

// trainRecord says what an adapter was made from.
type trainRecord struct {
	Format        int         `json:"format"`
	Base          baseModel   `json:"base"`
	Dataset       datasetUsed `json:"dataset"`
	Axolotl       string      `json:"axolotl"`
	ConfigSHA256  string      `json:"config_sha256"`
	AdapterSHA256 string      `json:"adapter_sha256"`
}

// baseModel identifies the base model by what its files hold, whatever the clone says.
type baseModel struct {
	Name string `json:"name"`
	// Files are the SHA-256 of every file in the model directory.
	Files map[string]string `json:"files"`
}

type datasetUsed struct {
	SHA256   string   `json:"samples_sha256"`
	Manifest manifest `json:"manifest"`
}

// example is one conversation in the format of Axolotl's chat_template datasets.
type example struct {
	Messages []chatMessage `json:"messages"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// train writes the training data and the Axolotl config to o.out. Unless it is a dry run, it then
// starts Axolotl, checks what it made and writes the record last, so a directory without one holds
// no finished adapter.
func train(o trainOptions) (datasetUsed, error) {
	if err := checkOutput(o.out, "--out"); err != nil {
		return datasetUsed{}, err
	}
	samples, used, err := readDataset(o.data)
	if err != nil {
		return used, err
	}
	config := trainingConfig(o.base, o.out)
	if err := os.MkdirAll(o.out, 0o755); err != nil {
		return used, err
	}
	if err := writeFile(filepath.Join(o.out, trainingFile), func(e *json.Encoder) error {
		for _, s := range samples {
			if err := e.Encode(exampleOf(s)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return used, err
	}
	configName := filepath.Join(o.out, axolotlConfig)
	if err := os.WriteFile(configName, config, 0o644); err != nil || o.dryRun {
		return used, err
	}

	before, err := hashFiles(o.base)
	if err != nil {
		return used, err
	}
	version, err := axolotl(o.axolotl, "--version").Output()
	if err != nil {
		return used, fmt.Errorf("cannot start %s, which does the training: %w", o.axolotl, err)
	}
	run := axolotl(o.axolotl, "train", configName)
	run.Stdout, run.Stderr = os.Stderr, os.Stderr
	if err := run.Run(); err != nil {
		return used, fmt.Errorf("%s failed: %w", o.axolotl, err)
	}
	adapter, err := checkAdapter(o.out)
	if err != nil {
		return used, err
	}
	after, err := hashFiles(o.base)
	if err != nil {
		return used, err
	}
	if !maps.Equal(before, after) {
		return used, fmt.Errorf("the base model in %s changed during the training; restore it and do not use this adapter", o.base)
	}
	hash := sha256.Sum256(config)
	return used, writeFile(filepath.Join(o.out, recordFile), func(e *json.Encoder) error {
		e.SetIndent("", "  ")
		return e.Encode(trainRecord{
			Format: recordFormat, Base: baseModel{Name: o.model, Files: before}, Dataset: used,
			Axolotl:      string(bytes.TrimSpace(version)),
			ConfigSHA256: hex.EncodeToString(hash[:]), AdapterSHA256: adapter,
		})
	})
}

// axolotl is a run of the training program that downloads nothing and reports nothing.
func axolotl(program string, args ...string) *exec.Cmd {
	cmd := exec.Command(program, args...)
	cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1", "AXOLOTL_DO_NOT_TRACK=1")
	return cmd
}

// readDataset reads what collect wrote, and refuses a dataset that is not complete.
func readDataset(dir string) ([]sample, datasetUsed, error) {
	var used datasetUsed
	name := filepath.Join(dir, manifestFile)
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, used, fmt.Errorf("no dataset, run `k-sense collect` first: %w", err)
	}
	m := &used.Manifest
	if err := json.Unmarshal(data, m); err != nil {
		return nil, used, fmt.Errorf("%s: %w", name, err)
	}
	if m.Format != datasetFormat {
		return nil, used, fmt.Errorf("%s has the format %d, want %d; run `k-sense collect` again", name, m.Format, datasetFormat)
	}
	name = filepath.Join(dir, samplesFile)
	file, err := os.Open(name)
	if err != nil {
		return nil, used, err
	}
	defer file.Close()
	hash := sha256.New()
	decoder := json.NewDecoder(io.TeeReader(bufio.NewReader(file), hash))
	var samples []sample
	for {
		var s sample
		err := decoder.Decode(&s)
		if errors.Is(err, io.EOF) {
			break
		}
		if err == nil && (s.Path == "" || s.Diff == "") {
			err = errors.New("it has no path or no diff")
		}
		if err != nil {
			return nil, used, fmt.Errorf("%s, sample %d: %w", name, len(samples)+1, err)
		}
		samples = append(samples, s)
	}
	if len(samples) == 0 || len(samples) != m.Samples {
		return nil, used, fmt.Errorf("%s has %d samples and %s says %d", name, len(samples), manifestFile, m.Samples)
	}
	used.SHA256 = hex.EncodeToString(hash.Sum(nil))
	return samples, used, nil
}

// exampleOf asks for the change of a sample in the words of its commit. The answer is the diff.
func exampleOf(s sample) example {
	var ask strings.Builder
	fmt.Fprintf(&ask, "Change %s.", s.Path)
	if s.Message != "" {
		fmt.Fprintf(&ask, "\n\n%s", s.Message)
	}
	for _, t := range s.Tests {
		fmt.Fprintf(&ask, "\n\nThe test %s changes too:\n\n%s", t.Path, strings.TrimRight(t.Diff, "\n"))
	}
	return example{Messages: []chatMessage{{Role: "user", Content: ask.String()}, {Role: "assistant", Content: s.Diff}}}
}

// trainingConfig is the Axolotl config of a run. Every value is JSON, which YAML includes.
//
// The numbers are those of Axolotl's own example for one GPU, examples/llama-3/lora-1b-kernels.yml
// in Axolotl 0.22.0. Nobody has tried them on this data yet.
func trainingConfig(base, out string) []byte {
	settings := []struct {
		name  string
		value any
	}{
		{"base_model", base},
		{"datasets", []map[string]any{{
			"path": filepath.Join(out, trainingFile), "ds_type": "json",
			"type": "chat_template", "roles_to_train": []string{"assistant"},
		}}},
		{"dataset_prepared_path", filepath.Join(out, "prepared")},
		{"output_dir", out},
		{"save_safetensors", true},

		{"adapter", "lora"},
		{"lora_r", 16},
		{"lora_alpha", 32},
		{"lora_target_modules", []string{"gate_proj", "down_proj", "up_proj", "q_proj", "v_proj", "k_proj", "o_proj"}},
		{"lora_mlp_kernel", true},
		{"lora_qkv_kernel", true},
		{"lora_o_kernel", true},

		// collect put fresh and replay samples in an order where every batch has both.
		{"shuffle_merged_datasets", false},
		{"curriculum_sampling", true},
		{"sample_packing", false},
		{"sequence_len", 2048},
		{"excess_length_strategy", "drop"},

		{"gradient_accumulation_steps", 2},
		{"micro_batch_size", 2},
		{"num_epochs", 1},
		{"optimizer", "adamw_8bit"},
		{"lr_scheduler", "cosine"},
		{"learning_rate", 0.0002},
		{"warmup_ratio", 0.1},
		{"weight_decay", 0.0},
		{"bf16", "auto"},
		{"activation_checkpointing", true},
		{"logging_steps", 1},
		{"seed", 42},
	}
	var text bytes.Buffer
	for _, s := range settings {
		value, err := json.Marshal(s.value)
		if err != nil {
			panic(err) // strings, numbers and lists of them
		}
		fmt.Fprintf(&text, "%s: %s\n", s.name, value)
	}
	return text.Bytes()
}

// hashFiles returns the SHA-256 of every file under dir, by its path in it.
func hashFiles(dir string) (map[string]string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(name string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, name)
		if err != nil {
			return err
		}
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		hash := sha256.New()
		if _, err := io.Copy(hash, f); err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = hex.EncodeToString(hash.Sum(nil))
		return nil
	})
	return files, err
}
