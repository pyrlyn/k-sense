package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// bench is a benchmark of two Kotlin tasks and one in Rust. In these tests a prompt is the name of
// the answer, and an answer passes when it is what `tests` holds.
const bench = `{"name": "made-up", "version": "1.2", "tasks": [
	{"id": "k1", "language": "kotlin", "prompt": "one", "tests": "fun one() = 1 < 2"},
	{"id": "k2", "language": "kotlin", "prompt": "two", "tests": "fun two() = 2"},
	{"id": "r1", "language": "rust", "prompt": "three", "tests": "fn three() {}"}]}`

const (
	one   = "fun one() = 1 < 2"
	two   = "Here it is:\n```kotlin\nfun two() = 2\n```\nIt returns 2.\n```\nnot this\n```"
	three = "fn three() {}"
)

// answers is what one model replies to a prompt.
type answers map[string]string

// server plays an OpenAI-compatible server and counts the requests.
func server(t *testing.T, models map[string]answers) (string, *int) {
	t.Helper()
	asked := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		var in struct {
			Model    string
			Messages []struct{ Role, Content string }
		}
		err := json.NewDecoder(r.Body).Decode(&in)
		if err != nil || r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" ||
			len(in.Messages) != 1 || in.Messages[0].Role != "user" {
			t.Errorf("request %s %s: %+v, %v", r.Method, r.URL.Path, in, err)
		}
		model, ok := models[in.Model]
		if !ok {
			http.Error(w, "no model "+in.Model, http.StatusNotFound)
			return
		}
		content, _ := json.Marshal(model[in.Messages[0].Content])
		fmt.Fprintf(w, `{"choices": [{"message": {"role": "assistant", "content": %s}}]}`, content)
	}))
	t.Cleanup(s.Close)
	return s.URL + "/v1", &asked
}

func write(t *testing.T, name, text string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	return name
}

func safetensors(header string) string {
	return string(binary.LittleEndian.AppendUint64(nil, uint64(len(header)))) + header + "\x01\x02"
}

// setUp writes the files of a run to dir and returns its arguments.
func setUp(t *testing.T, dir, endpoint string) []string {
	t.Helper()
	adapter := filepath.Join(dir, "adapter")
	write(t, filepath.Join(adapter, adapterConfig), `{"peft_type": "LORA", "r": 16}`, 0o644)
	write(t, filepath.Join(adapter, adapterWeights),
		safetensors(`{"a": {"dtype": "U8", "shape": [2], "data_offsets": [0, 2]}}`), 0o644)
	return []string{
		"eval", "--endpoint", endpoint, "--adapter", adapter,
		"--benchmark", write(t, filepath.Join(dir, "bench.json"), bench, 0o644),
		"--judge", write(t, filepath.Join(dir, "judge.sh"), `#!/bin/sh
case "$1" in kotlin | rust) ;; *) exit 3 ;; esac
[ "$(cat answer)" = "$(cat tests)" ] || exit 1
`, 0o755),
		"--out", filepath.Join(dir, "results", resultFile), "--publish-to", filepath.Join(dir, "published"),
	}
}

func readEvaluation(t *testing.T, name string) evaluation {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var e evaluation
	if err := json.Unmarshal(data, &e); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestEvalScoresBothModelsOnTheSameTasks(t *testing.T) {
	endpoint, asked := server(t, map[string]answers{
		defaultModel: {"one": one, "two": "fun two() = 3", "three": three},
		"k-sense":    {"one": one, "two": two, "three": three},
	})
	dir := t.TempDir()
	if code, stderr := kSense(t, dir, append(setUp(t, dir, endpoint), "--deploy")...); code != 0 {
		t.Fatalf("exit code %d: %s", code, stderr)
	}
	e := readEvaluation(t, filepath.Join(dir, "results", resultFile))
	if want := (score{Tasks: 2, Base: 1, Adapter: 2}); e.Kotlin != want {
		t.Errorf("Kotlin: %+v, want %+v", e.Kotlin, want)
	}
	if want := (score{Tasks: 1, Base: 1, Adapter: 1}); e.Other != want {
		t.Errorf("other languages: %+v, want %+v", e.Other, want)
	}
	if want := (taskResult{ID: "k2", Language: "kotlin", Adapter: true}); len(e.Results) != 3 || e.Results[1] != want {
		t.Errorf("results %+v, want %+v second", e.Results, want)
	}
	if e.Benchmark.Name != "made-up" || e.Benchmark.Version != "1.2" || len(e.Benchmark.SHA256) != 64 {
		t.Errorf("benchmark %+v", e.Benchmark)
	}
	if *asked != 6 {
		t.Errorf("%d requests, want 6", *asked)
	}

	// --deploy left an adapter that a server can load, with the evaluation that allowed it.
	published := filepath.Join(dir, "published")
	if hash, err := checkAdapter(published); err != nil || hash != e.AdapterSHA256 {
		t.Errorf("published adapter: %q, %v, want %q", hash, err, e.AdapterSHA256)
	}
	if got := readEvaluation(t, filepath.Join(published, resultFile)); !reflect.DeepEqual(got, e) {
		t.Errorf("published evaluation %+v, want %+v", got, e)
	}
}

func TestDeployOnlyABetterAdapter(t *testing.T) {
	all := answers{"one": one, "two": two, "three": three}
	cases := []struct {
		name        string
		base, tuned answers
		want        string
	}{
		{"as good at Kotlin", all, all, "not better at Kotlin"},
		{"worse elsewhere", answers{"one": one, "three": three}, answers{"one": one, "two": two}, "lost general coding skill"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			endpoint, _ := server(t, map[string]answers{defaultModel: c.base, "k-sense": c.tuned})
			dir := t.TempDir()
			args := setUp(t, dir, endpoint)
			if code, stderr := kSense(t, dir, args...); code != 0 {
				t.Fatalf("without --deploy: exit code %d: %s", code, stderr)
			}
			code, stderr := kSense(t, dir, append(args, "--deploy")...)
			if code != 1 || !strings.Contains(stderr, "not published") || !strings.Contains(stderr, c.want) {
				t.Errorf("exit code %d, want 1 with %q in: %s", code, c.want, stderr)
			}
			if _, err := os.Stat(filepath.Join(dir, "published")); err == nil {
				t.Error("it published")
			}
		})
	}
}

// A run that cannot be completed must not leave scores.
func TestEvalStopsOnWhatItCannotMeasure(t *testing.T) {
	endpoint, asked := server(t, map[string]answers{defaultModel: {}, "k-sense": {}})
	cases := []struct {
		name   string
		change func(dir string) []string // writes files and returns more flags
		want   string
	}{
		{"unknown model", func(string) []string { return []string{"--tuned", "other"} }, "no model other"},
		{"no server", func(string) []string { return []string{"--endpoint", "http://127.0.0.1:1/v1"} }, "127.0.0.1:1"},
		{"broken judge", func(dir string) []string {
			write(t, filepath.Join(dir, "judge.sh"), "#!/bin/sh\necho no compiler\nexit 2\n", 0o755)
			return nil
		}, "no compiler"},
		{"no judge", func(string) []string { return []string{"--judge", "./missing"} }, "missing"},
		{"benchmark without a version", func(dir string) []string {
			write(t, filepath.Join(dir, "bench.json"), strings.Replace(bench, "1.2", "", 1), 0o644)
			return nil
		}, "a version"},
		{"only Kotlin", func(dir string) []string {
			write(t, filepath.Join(dir, "bench.json"), strings.Replace(bench, "rust", "kotlin", 1), 0o644)
			return nil
		}, "other languages"},
		{"the same task twice", func(dir string) []string {
			write(t, filepath.Join(dir, "bench.json"), strings.Replace(bench, "k2", "k1", 1), 0o644)
			return nil
		}, "two tasks k1"},
		{"no adapter", func(string) []string { return []string{"--adapter", "missing"} }, "no adapter"},
		{"other kind of adapter", func(dir string) []string {
			write(t, filepath.Join(dir, "adapter", adapterConfig), `{"peft_type": "IA3"}`, 0o644)
			return nil
		}, "want LORA"},
		{"LFS pointer", func(dir string) []string {
			write(t, filepath.Join(dir, "adapter", adapterWeights), "version https://git-lfs.github.com/spec/v1\n", 0o644)
			return nil
		}, "not a safetensors file"},
		{"no tensors", func(dir string) []string {
			write(t, filepath.Join(dir, "adapter", adapterWeights), safetensors(`{"__metadata__": {}}`), 0o644)
			return nil
		}, "no tensors"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			args := setUp(t, dir, endpoint)
			code, stderr := kSense(t, dir, append(args, c.change(dir)...)...)
			if code != 1 || !strings.Contains(stderr, c.want) {
				t.Errorf("exit code %d, want 1 with %q in: %s", code, c.want, stderr)
			}
			if _, err := os.Stat(filepath.Join(dir, "results")); err == nil {
				t.Error("it wrote a result")
			}
		})
	}

	// --deploy looks at its directory before it spends time on the models.
	dir := t.TempDir()
	args := append(setUp(t, dir, endpoint), "--deploy")
	write(t, filepath.Join(dir, "published", "old"), "", 0o644)
	*asked = 0
	code, stderr := kSense(t, dir, args...)
	if code != 1 || !strings.Contains(stderr, "--publish-to") || *asked != 0 {
		t.Errorf("exit code %d after %d requests: %s", code, *asked, stderr)
	}
}
