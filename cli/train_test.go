package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// dataset collects a small dataset from a made-up history and returns its directory.
func dataset(t *testing.T) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "dataset")
	if _, err := collect(options(out, history(t))); err != nil {
		t.Fatal(err)
	}
	return out
}

// program plays Axolotl: it checks how it is called, runs extra in a shell and leaves an adapter in
// the output_dir of the config.
func program(t *testing.T, extra string) string {
	t.Helper()
	adapter := write(t, filepath.Join(t.TempDir(), "weights"),
		safetensors(`{"a": {"dtype": "U8", "shape": [2], "data_offsets": [0, 2]}}`), 0o644)
	return write(t, filepath.Join(t.TempDir(), "axolotl"), `#!/bin/sh
set -e
[ "$HF_HUB_OFFLINE$AXOLOTL_DO_NOT_TRACK" = 11 ] || { echo "not offline" >&2; exit 9; }
[ "$1" = --version ] && { echo "axolotl, version 1.2.3"; exit; }
[ "$1" = train ]
out=$(sed -n 's/^output_dir: "\(.*\)"$/\1/p' "$2")
base=$(sed -n 's/^base_model: "\(.*\)"$/\1/p' "$2")
echo '{"peft_type": "LORA"}' >"$out/adapter_config.json"
cp '`+adapter+`' "$out/adapter_model.safetensors"
`+extra+"\n", 0o755)
}

// training is a run with real-looking weights and the program above.
func training(t *testing.T, extra string) trainOptions {
	t.Helper()
	models := writeModel(t, map[string]string{"model.safetensors": "weights", "config.json": "{}"})
	return trainOptions{
		data: dataset(t), model: defaultModel, base: filepath.Join(models, defaultModel),
		out: filepath.Join(t.TempDir(), "adapter"), axolotl: program(t, extra),
	}
}

func sum(text string) string {
	hash := sha256.Sum256([]byte(text))
	return hex.EncodeToString(hash[:])
}

func read(t *testing.T, elem ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(elem...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTrainRecordsWhatTheAdapterIsMadeOf(t *testing.T) {
	o := training(t, "")
	if _, err := train(o); err != nil {
		t.Fatal(err)
	}
	var r trainRecord
	if err := json.Unmarshal([]byte(read(t, o.out, recordFile)), &r); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"model.safetensors": sum("weights"), "config.json": sum("{}")}
	if len(r.Base.Files) != 2 || r.Base.Files["model.safetensors"] != want["model.safetensors"] ||
		r.Base.Files["config.json"] != want["config.json"] || r.Base.Name != defaultModel {
		t.Errorf("base = %+v, want the files %v", r.Base, want)
	}
	if r.Dataset.SHA256 != sum(read(t, o.data, samplesFile)) || len(r.Dataset.Manifest.Sources) != 1 {
		t.Errorf("dataset = %+v", r.Dataset)
	}
	if r.ConfigSHA256 != sum(read(t, o.out, axolotlConfig)) || r.AdapterSHA256 != sum(read(t, o.out, adapterWeights)) {
		t.Errorf("the hashes of the config and of the adapter are wrong: %+v", r)
	}
	if r.Axolotl != "axolotl, version 1.2.3" {
		t.Errorf("axolotl = %q", r.Axolotl)
	}

	// The record goes with the adapter when it is published.
	published := filepath.Join(t.TempDir(), "published")
	if err := publish(o.out, published, evaluation{AdapterSHA256: r.AdapterSHA256}); err != nil {
		t.Fatal(err)
	}
	if read(t, published, recordFile) != read(t, o.out, recordFile) {
		t.Error("another record was published")
	}
}

func TestTrainMakesNoRecordOfABadRun(t *testing.T) {
	cases := []struct{ name, extra, text string }{
		{"the program fails", "exit 7", "exit status 7"},
		{"no adapter", `rm "$out/adapter_model.safetensors"`, "no adapter"},
		{"an adapter of another kind", `echo '{"peft_type": "IA3"}' >"$out/adapter_config.json"`, "IA3"},
		{"changed weights", `echo more >>"$base/model.safetensors"`, "changed during the training"},
		{"a new file in the base model", `touch "$base/extra.safetensors"`, "changed during the training"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := training(t, c.extra)
			_, err := train(o)
			if err == nil || !strings.Contains(err.Error(), c.text) {
				t.Errorf("error = %v, want one with %q", err, c.text)
			}
			if _, err := os.Stat(filepath.Join(o.out, recordFile)); !os.IsNotExist(err) {
				t.Errorf("there is a record: %v", err)
			}
			if _, err := train(o); err == nil || !strings.Contains(err.Error(), "--out") {
				t.Errorf("a second run into the same directory: %v", err)
			}
		})
	}
}

func TestDryRunWritesTheDataAndTheConfig(t *testing.T) {
	o := training(t, "")
	o.dryRun, o.axolotl = true, "no-such-program"
	o.base = filepath.Join(writeModel(t, nil), defaultModel)
	if _, err := train(o); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(o.out)
	if err != nil || len(entries) != 2 {
		t.Fatalf("%v, %v, want the data and the config", entries, err)
	}

	config := map[string]json.RawMessage{}
	for _, line := range strings.Split(strings.TrimSpace(read(t, o.out, axolotlConfig)), "\n") {
		name, value, ok := strings.Cut(line, ": ")
		if _, twice := config[name]; !ok || twice || !json.Valid([]byte(value)) {
			t.Errorf("the line %q of the config", line)
		}
		config[name] = json.RawMessage(value)
	}
	var data []struct{ Path, Type string }
	if err := json.Unmarshal(config["datasets"], &data); err != nil || len(data) != 1 || data[0].Type != "chat_template" {
		t.Fatalf("datasets = %s: %v", config["datasets"], err)
	}
	for name, want := range map[string]string{
		"adapter": `"lora"`, "save_safetensors": "true", "base_model": quoted(o.base), "output_dir": quoted(o.out),
		// The order of the dataset holds the mix of fresh and replay samples.
		"shuffle_merged_datasets": "false", "curriculum_sampling": "true", "sample_packing": "false",
	} {
		if string(config[name]) != want {
			t.Errorf("%s = %s, want %s", name, config[name], want)
		}
	}

	samples, _, err := readDataset(o.data)
	if err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(strings.NewReader(read(t, data[0].Path)))
	n := 0
	for ; lines.Scan(); n++ {
		var e example
		if err := json.Unmarshal(lines.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		if len(e.Messages) != 2 || e.Messages[0].Role != "user" || e.Messages[1].Role != "assistant" ||
			!strings.Contains(e.Messages[0].Content, samples[n].Path) || e.Messages[1].Content != samples[n].Diff {
			t.Errorf("example %d = %+v, want the sample %+v", n, e, samples[n])
		}
	}
	if n != len(samples) {
		t.Errorf("%d examples of %d samples", n, len(samples))
	}
}

func quoted(text string) string {
	value, _ := json.Marshal(text)
	return string(value)
}

func TestExampleOfAFix(t *testing.T) {
	got := exampleOf(sample{
		Path: "A.kt", Message: "fix: sum", Diff: "@@ -1 +1 @@\n-a\n+b\n",
		Tests: []testChange{{Path: "ATest.kt", Diff: "@@ -1 +1 @@\n-c\n+d\n"}},
	})
	want := "Change A.kt.\n\nfix: sum\n\nThe test ATest.kt changes too:\n\n@@ -1 +1 @@\n-c\n+d"
	if got.Messages[0].Content != want || got.Messages[1].Content != "@@ -1 +1 @@\n-a\n+b\n" {
		t.Errorf("got %+v", got.Messages)
	}
	if text := exampleOf(sample{Path: "A.kt"}).Messages[0].Content; text != "Change A.kt." {
		t.Errorf("without a message: %q", text)
	}
}

func TestTrainRefusesADatasetThatIsNotComplete(t *testing.T) {
	good := `{"path":"A.kt","diff":"d"}`
	cases := []struct{ name, manifest, samples, text string }{
		{"no manifest", "", good, "k-sense collect"},
		{"another format", `{"format":2,"samples":1}`, good, "the format 2"},
		{"no samples", `{"format":1,"samples":0}`, "", "0 samples"},
		{"a sample is missing", `{"format":1,"samples":2}`, good, "1 samples"},
		{"a broken line", `{"format":1,"samples":2}`, good + "\n{", "sample 2"},
		{"a sample without a diff", `{"format":1,"samples":1}`, `{"path":"A.kt"}`, "no diff"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := training(t, "")
			o.data = t.TempDir()
			if c.manifest != "" {
				write(t, filepath.Join(o.data, manifestFile), c.manifest, 0o644)
			}
			write(t, filepath.Join(o.data, samplesFile), c.samples, 0o644)
			_, err := train(o)
			if err == nil || !strings.Contains(err.Error(), c.text) {
				t.Errorf("error = %v, want one with %q", err, c.text)
			}
			if _, err := os.Stat(o.out); !os.IsNotExist(err) {
				t.Errorf("--out was made: %v", err)
			}
		})
	}
}
