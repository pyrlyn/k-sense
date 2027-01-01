package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFindProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits for every user")
	}
	dir := t.TempDir()
	want := filepath.Join(dir, "tool")
	if err := os.WriteFile(want, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if got, err := findProgram("tool"); err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
	if _, err := findProgram("other"); err == nil {
		t.Error("a program that is not there was found")
	}

	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := findProgram("tool"); err == nil || !strings.Contains(err.Error(), "every user can write") {
		t.Errorf("a directory that every user can write to: got %v", err)
	}

	t.Chdir(dir)
	t.Setenv("PATH", ".")
	if _, err := findProgram("tool"); err == nil {
		t.Error("a program of the current directory was taken")
	}
}
