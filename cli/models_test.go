package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeModel(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	model := filepath.Join(dir, defaultModel)
	if err := os.MkdirAll(model, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(model, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestResolveModelWeights(t *testing.T) {
	pointer := string(lfsPointer) + "\noid sha256:abc\nsize 10\n"
	cases := []struct {
		name    string
		files   map[string]string
		present bool
	}{
		{"real weights", map[string]string{"model.safetensors": "weights"}, true},
		{"lfs pointer", map[string]string{"model.safetensors": pointer}, false},
		{"empty weight file", map[string]string{"model.safetensors": ""}, false},
		{"one empty shard", map[string]string{"a.safetensors": "weights", "b.safetensors": ""}, false},
		{"no weight files", map[string]string{"README.md": "docs"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := writeModel(t, c.files)
			_, present, err := resolveModel(dir, defaultModel)
			if err != nil {
				t.Fatal(err)
			}
			if present != c.present {
				t.Fatalf("present = %v, want %v", present, c.present)
			}
		})
	}
}

func TestResolveModelUnknown(t *testing.T) {
	if _, _, err := resolveModel(t.TempDir(), "nope"); err == nil {
		t.Fatal("unknown model accepted")
	}
}
