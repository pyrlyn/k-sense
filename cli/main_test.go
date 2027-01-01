package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets the test binary act as k-sense, so that tests see real exit codes.
func TestMain(m *testing.M) {
	if os.Getenv("K_SENSE_TEST_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// kSense runs the CLI in dir and returns its exit code and standard error.
func kSense(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd := exec.Command(self, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "K_SENSE_TEST_MAIN=1")
	cmd.Stderr = &stderr
	var exit *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), stderr.String()
}

func TestExitCodes(t *testing.T) {
	cases := []struct {
		name string
		args string
		want int
		text string
	}{
		{"no weights", "train", 1, "--dry-run"},
		{"no dataset", "train --dry-run --data nope", 1, "k-sense collect"},
		{"no regularizer yet", "train --dry-run --ewc", 1, "--ewc"},
		{"no source", "collect", 2, "--repo"},
		// The ratios pass their check, which comes before the one for a source.
		{"lowest ratios", "collect --kotlin-ratio 0 --replay 0", 2, "--repo"},
		{"highest ratios", "collect --kotlin-ratio 1 --replay 1", 2, "--repo"},
		{"negative limit", "collect --limit -1", 2, "--limit"},
		{"negative kotlin ratio", "collect --kotlin-ratio -0.1", 2, "--kotlin-ratio"},
		{"kotlin ratio above 1", "collect --kotlin-ratio 80", 2, "--kotlin-ratio"},
		{"negative replay", "collect --replay=-1", 2, "--replay"},
		{"replay above 1", "collect --replay 1.01", 2, "--replay"},
		{"ratio that is not a number", "collect --replay NaN", 2, "--replay"},
		{"extra argument of collect", "collect qwen2.5-coder-7b", 2, `"qwen2.5-coder-7b"`},
		{"extra argument of train", "train --ewc true", 2, `"true"`},
		{"extra argument of eval", "eval out/adapter", 2, `"out/adapter"`},
		{"no benchmark", "eval --judge true", 2, "--benchmark"},
		{"no judge", "eval --benchmark b.json", 2, "--judge"},
		{"one model twice", "eval --benchmark b --judge true --base a --tuned a", 2, "--tuned"},
		{"invalid flag", "collect --nope", 2, "nope"},
		{"unknown model", "collect --model nope --repo .", 1, "nope"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// The repository root, where the README quick start runs.
			code, stderr := kSense(t, "..", strings.Fields(c.args)...)
			if code != c.want || !strings.Contains(stderr, c.text) {
				t.Fatalf("exit code %d, want %d with %q in: %s", code, c.want, c.text, stderr)
			}
		})
	}
}

func TestReadmeQuickStart(t *testing.T) {
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(readme), "## Quick start")
	_, block, _ := strings.Cut(section, "```\n")
	block, _, _ = strings.Cut(block, "```")
	const binary = "./cli/k-sense "
	ran := 0
	for _, line := range strings.Split(block, "\n") {
		if text, ok := strings.CutPrefix(line, binary); ok {
			ran++
			args := strings.Fields(strings.Replace(text, "../my-kotlin-app", history(t), 1))
			switch args[0] {
			case "collect":
				args = append(args, "--out", filepath.Join(t.TempDir(), "dataset"))
			case "train":
				args = append(args, "--data", dataset(t), "--out", filepath.Join(t.TempDir(), "adapter"))
			case "eval":
				// The last value of a flag wins, so the files and the server of the test replace the example's.
				same := answers{"one": one}
				endpoint, _ := server(t, map[string]answers{defaultModel: same, "k-sense": same})
				args = append(args, setUp(t, t.TempDir(), endpoint)[1:]...)
			}
			if code, stderr := kSense(t, "..", args...); code != 0 {
				t.Errorf("%s: exit code %d: %s", line, code, stderr)
			}
		}
	}
	if ran != 3 {
		t.Fatalf("ran %d commands that start with %q, want 3: %s", ran, binary, block)
	}
}

func TestFetchHint(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	model := filepath.Join("models", defaultModel)
	for _, dir := range []string{
		filepath.Join(repo, ".git"), filepath.Join(repo, "cli"), filepath.Join(repo, model),
		filepath.Join(repo, "nested", model), filepath.Join(base, "plain", model),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const pull = `lfs pull --include "models/qwen2.5-coder-7b/**"`
	cases := []struct {
		name, cwd, modelsDir, want string
	}{
		{"from the root", repo, "models", "`git " + pull + "`"},
		{"from cli", filepath.Join(repo, "cli"), "../models", "`git " + pull + "`"},
		{"absolute path", repo, filepath.Join(repo, "models"), "`git " + pull + "`"},
		{"nested directory", repo, "nested/models", `"nested/models/qwen2.5-coder-7b/**"`},
		{"from outside the repository", base, "repo/models", `git -C "` + repo + `" ` + pull},
		{"no repository", base, "plain/models", "not in a git repository"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, stderr := kSense(t, c.cwd, "train", "--models-dir", c.modelsDir)
			if code != 1 || !strings.Contains(stderr, c.want) {
				t.Fatalf("exit code %d, want 1 with %q in: %s", code, c.want, stderr)
			}
		})
	}
}
