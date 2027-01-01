package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// fileChange is what one commit did to one file.
type fileChange struct {
	path string
	diff string
}

// commit is one change of the history, without its author.
type commit struct {
	hash    string
	time    time.Time
	message string
	files   []fileChange
}

var commitHash = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// gitProgram is the git that every command of a run uses, looked up once.
var gitProgram = sync.OnceValues(func() (string, error) { return findProgram("git") })

// findProgram returns the absolute path of the program that PATH names. A program in a directory
// that every user can write to is refused, because anyone could have put it there.
func findProgram(name string) (string, error) {
	path, err := exec.LookPath(name) // an error for a match in the current directory
	if err != nil {
		return "", err
	}
	if path, err = filepath.Abs(path); err != nil {
		return "", err
	}
	dir := filepath.Dir(path)
	info, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	// Windows has no such permission bits, and Go reports them as set.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o002 != 0 {
		return "", fmt.Errorf("refusing to run %s: every user can write to %s, which is in PATH", path, dir)
	}
	return path, nil
}

// gitCommand runs git in dir with the settings of that repository that could change the output, or
// start another program, switched off.
func gitCommand(dir string, args ...string) *exec.Cmd {
	program, err := gitProgram()
	cmd := exec.Command(program, append([]string{
		"-C", dir, "-c", "core.fsmonitor=false", "-c", "core.quotePath=false", "-c", "log.showSignature=false",
	}, args...)...)
	if err != nil {
		cmd.Err = err // what starting it returns
	}
	return cmd
}

// git returns the output of a git command in dir, without the last newline.
func git(dir string, args ...string) (string, error) {
	cmd := gitCommand(dir, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s in %s: %w: %s", args[0], dir, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

// readHistory calls visit for every commit that head can reach, newest first. Merges are left out,
// because their changes are in the commits they merge. So is a commit without a parent: its diff is
// the whole tree, which is a copy of the repository and not a change. In a shallow clone that is
// the oldest commit.
func readHistory(dir, head string, visit func(commit)) error {
	cmd := gitCommand(dir, "log", "--no-merges", "--min-parents=1", "--no-renames", "--diff-filter=AM",
		"--no-color", "--no-ext-diff", "--no-textconv", "--encoding=UTF-8", "--unified=3",
		"--src-prefix=a/", "--dst-prefix=b/", "--patch", "--format=%x00%H%x00%ct%x00%B%x00", head, "--")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	readErr := parseLog(bufio.NewReaderSize(out, 1<<16), visit)
	if readErr != nil {
		_, _ = io.Copy(io.Discard, out) // lets git end
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git log in %s: %w: %s", dir, err, strings.TrimSpace(stderr.String()))
	}
	return readErr
}

// parseLog reads the NUL-separated fields of readHistory: hash, time, message and patch.
func parseLog(r *bufio.Reader, visit func(commit)) error {
	field := func() (string, error) {
		text, err := r.ReadString(0)
		if errors.Is(err, io.EOF) && text != "" {
			return text, nil
		}
		return strings.TrimSuffix(text, "\x00"), err
	}
	if _, err := field(); errors.Is(err, io.EOF) { // what is before the first commit: nothing
		return nil
	}
	hash, err := field()
	for err == nil {
		var c commit
		c.hash = hash
		stamp, err1 := field()
		message, err2 := field()
		patch, err3 := field()
		if err := errors.Join(err1, err2); err != nil || !commitHash.MatchString(hash) {
			return fmt.Errorf("unexpected output of git log near %.50q: %w", hash, errors.Join(err, io.ErrUnexpectedEOF))
		}
		seconds, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil {
			return fmt.Errorf("commit %s: %w", hash, err)
		}
		c.time, c.message = time.Unix(seconds, 0).UTC(), message
		// A NUL in a file that git takes for text splits the patch; the parts up to the next hash
		// belong to it.
		next, nextErr := field()
		for nextErr == nil && !commitHash.MatchString(next) {
			patch += "\x00" + next
			next, nextErr = field()
		}
		c.files = splitPatch(patch)
		visit(c)
		if err3 != nil || errors.Is(nextErr, io.EOF) {
			return nil
		}
		hash, err = next, nextErr
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// splitPatch cuts the patch of a commit into its files. A file without text hunks (binary, or only
// a new mode) is left out, and so is one whose name git has to quote.
func splitPatch(patch string) []fileChange {
	var files []fileChange
	// A line inside a hunk starts with a space, "+", "-" or "\", so this is always a header.
	for _, part := range strings.Split("\n"+patch, "\ndiff --git ")[1:] {
		header, hunks, found := strings.Cut(part, "\n@@ ")
		if !found {
			continue
		}
		_, name, found := strings.Cut(header, "\n+++ b/")
		if !found {
			continue
		}
		// git ends the name with a tab when it has a space in it.
		name = strings.TrimSuffix(name, "\t")
		files = append(files, fileChange{path: name, diff: "@@ " + strings.TrimRight(hunks, "\n") + "\n"})
	}
	return files
}

// addedLines returns the lines a diff adds, without indentation and without empty lines.
func addedLines(diff string) []string {
	var lines []string
	for _, line := range strings.Split(diff, "\n") {
		if text, ok := strings.CutPrefix(line, "+"); ok {
			if text = strings.TrimSpace(text); text != "" {
				lines = append(lines, text)
			}
		}
	}
	return lines
}

// treeReader reads files of one commit through a single git process.
type treeReader struct {
	head  string
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   *bufio.Reader
	lines map[string]map[string]bool
}

func newTreeReader(dir, head string) (*treeReader, error) {
	cmd := gitCommand(dir, "cat-file", "--batch")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &treeReader{head: head, cmd: cmd, in: in, out: bufio.NewReader(out), lines: map[string]map[string]bool{}}, nil
}

func (t *treeReader) close() error {
	_ = t.in.Close()
	return t.cmd.Wait()
}

// file returns the content of path, or false when the commit has no such file.
func (t *treeReader) file(path string) (string, bool, error) {
	if _, err := fmt.Fprintf(t.in, "%s:%s\n", t.head, path); err != nil {
		return "", false, err
	}
	reply, err := t.out.ReadString('\n')
	if err != nil {
		return "", false, fmt.Errorf("git cat-file: %w", err)
	}
	fields := strings.Fields(reply)
	size, err := strconv.ParseInt(fields[len(fields)-1], 10, 64)
	if err != nil { // "<name> missing"
		return "", false, nil
	}
	content := make([]byte, size+1) // and the newline after it
	if _, err := io.ReadFull(t.out, content); err != nil {
		return "", false, fmt.Errorf("git cat-file: %w", err)
	}
	return string(content[:size]), fields[len(fields)-2] == "blob", nil
}

// survives reports whether at least half of the lines are still in path.
func (t *treeReader) survives(path string, lines []string) (bool, error) {
	now, known := t.lines[path]
	if !known {
		content, _, err := t.file(path)
		if err != nil {
			return false, err
		}
		now = map[string]bool{}
		for _, line := range strings.Split(content, "\n") {
			now[strings.TrimSpace(line)] = true
		}
		t.lines[path] = now
	}
	left := 0
	for _, line := range lines {
		if now[line] {
			left++
		}
	}
	return 2*left >= len(lines), nil
}
