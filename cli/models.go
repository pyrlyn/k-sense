package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// knownModels maps model names to their directories under models/.
// Weights in those directories are tracked with Git LFS.
var knownModels = map[string]string{
	"qwen2.5-coder-7b":       "qwen2.5-coder-7b",
	"deepseek-coder-v2-lite": "deepseek-coder-v2-lite",
}

const defaultModel = "qwen2.5-coder-7b"

var lfsPointer = []byte("version https://git-lfs.github.com/spec/v1")

// resolveModel returns the local path of a model under modelsDir and
// reports whether its weight files are present (not LFS pointers).
func resolveModel(modelsDir, name string) (string, bool, error) {
	dir, ok := knownModels[name]
	if !ok {
		return "", false, fmt.Errorf("unknown model %q", name)
	}
	path := filepath.Join(modelsDir, dir)
	if _, err := os.Stat(path); err != nil {
		return "", false, fmt.Errorf("model directory %s: %w", path, err)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return "", false, err
	}
	present := false
	for _, e := range entries {
		if e.IsDir() || !isWeightFile(e.Name()) {
			continue
		}
		head := make([]byte, len(lfsPointer))
		f, err := os.Open(filepath.Join(path, e.Name()))
		if err != nil {
			return "", false, err
		}
		// io.ReadFull, not a single Read: one Read may return fewer bytes than the file holds.
		n, err := io.ReadFull(f, head)
		f.Close()
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return "", false, err
		}
		// An empty file (an interrupted download or checkout) is not weights, and neither is a pointer.
		if n == 0 || bytes.Equal(head[:n], lfsPointer) {
			return path, false, nil
		}
		present = true
	}
	return path, present, nil
}

func isWeightFile(name string) bool {
	for _, ext := range []string{".safetensors", ".bin", ".gguf", ".pt"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

func modelStatus(modelsDir, name string) (string, error) {
	path, present, err := resolveModel(modelsDir, name)
	if err != nil {
		return "", err
	}
	if !present {
		fmt.Fprintf(os.Stderr, "warning: no weights in %s; %s\n", path, fetchHint(path))
	}
	return path, nil
}

// fetchHint says how to get the weights of the model directory path. Git LFS matches --include
// against paths relative to the repository root, whatever the current directory is.
func fetchHint(path string) string {
	root, rel := repoRoot(path)
	if root == "" {
		return "it is not in a git repository, so point --models-dir at the models/ directory of a clone"
	}
	git := "git"
	if here, _ := repoRoot("."); here != root {
		git = fmt.Sprintf("git -C %q", root)
	}
	return fmt.Sprintf("run `%s lfs pull --include \"%s/**\"`", git, filepath.ToSlash(rel))
}

// repoRoot returns the root of the git repository that holds path and the path relative to it, or
// two empty strings when there is none.
func repoRoot(path string) (root, rel string) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", ""
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return "", ""
	}
	for dir := abs; ; dir = filepath.Dir(dir) {
		// .git is a file, not a directory, in a worktree or a submodule.
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			if rel, err = filepath.Rel(dir, abs); err != nil {
				return "", ""
			}
			return dir, rel
		}
		if dir == filepath.Dir(dir) {
			return "", ""
		}
	}
}
