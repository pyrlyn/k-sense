package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	datasetFormat = 1
	samplesFile   = "samples.jsonl"
	manifestFile  = "dataset.json"
	// maxDiffBytes leaves out generated code and bulk edits.
	maxDiffBytes = 32 << 10
)

// languages are the file extensions that count as code. Only Kotlin has a share of its own.
var languages = map[string]string{
	".kt": "kotlin", ".kts": "kotlin", ".java": "java", ".js": "javascript", ".jsx": "javascript",
	".mjs": "javascript", ".ts": "typescript", ".tsx": "typescript", ".rs": "rust", ".swift": "swift",
	".go": "go", ".py": "python", ".c": "c", ".h": "c", ".cc": "cpp", ".cpp": "cpp", ".hpp": "cpp",
	".cs": "csharp", ".rb": "ruby", ".php": "php", ".scala": "scala", ".groovy": "groovy",
}

// sample is one line of the dataset: what one commit did to one file, and why.
type sample struct {
	ID       string    `json:"id"`
	Role     string    `json:"role"`
	Kind     string    `json:"kind"`
	Language string    `json:"language"`
	Source   string    `json:"source"`
	Commit   string    `json:"commit"`
	Date     time.Time `json:"date"`
	Path     string    `json:"path"`
	Message  string    `json:"message"`
	Diff     string    `json:"diff"`
	// Tests are the tests changed by the same commit, for a sample of kind "fix".
	Tests []testChange `json:"tests,omitempty"`
}

type testChange struct {
	Path string `json:"path"`
	Diff string `json:"diff"`
}

const (
	roleFresh  = "fresh"
	roleReplay = "replay"
	kindChange = "change"
	kindFix    = "fix"
	kindTest   = "test"
)

// source is one repository the dataset was made from.
type source struct {
	Name    string  `json:"name"`
	URL     string  `json:"url,omitempty"`
	Commit  string  `json:"commit"`
	License license `json:"license"`
}

// manifest describes the dataset. It has no time of its own, so the same input gives the same files.
type manifest struct {
	Format      int            `json:"format"`
	Model       string         `json:"model"`
	KotlinRatio float64        `json:"kotlin_ratio"`
	Replay      float64        `json:"replay"`
	FreshDays   int            `json:"fresh_days"`
	Limit       int            `json:"limit,omitempty"`
	Sources     []source       `json:"sources"`
	Samples     int            `json:"samples"`
	Mix         map[string]int `json:"mix"`
	// Available is how many samples there were to choose from, per part of the mix.
	Available map[string]int `json:"available"`
	// LeftOut counts the changes that did not become a sample, by reason.
	LeftOut map[string]int `json:"left_out"`
}

type collectOptions struct {
	repos       []string
	out         string
	model       string
	kotlinRatio float64
	replay      float64
	freshDays   int
	limit       int
}

// collect reads the history of the repositories and writes the dataset.
func collect(o collectOptions) (manifest, error) {
	m := manifest{
		Format: datasetFormat, Model: o.model, KotlinRatio: o.kotlinRatio, Replay: o.replay,
		FreshDays: o.freshDays, Limit: o.limit,
		Mix: map[string]int{}, Available: map[string]int{}, LeftOut: map[string]int{},
	}
	if err := checkOutput(o.out, "--out"); err != nil {
		return m, err
	}
	var all []sample
	names := map[string]bool{}
	for _, repo := range o.repos {
		src, samples, err := readSource(repo, o.freshDays, m.LeftOut)
		if err != nil {
			return m, err
		}
		if names[src.Name] {
			return m, fmt.Errorf("two sources are named %q; each repository counts once", src.Name)
		}
		names[src.Name] = true
		m.Sources = append(m.Sources, src)
		all = append(all, samples...)
	}
	chosen, err := mix(all, &m)
	if err != nil {
		return m, err
	}
	m.Samples = len(chosen)
	return m, writeDataset(o.out, chosen, m)
}

// checkOutput refuses to mix new files with those that are already in dir, the value of flag.
func checkOutput(dir, flag string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil && len(entries) > 0 {
		return fmt.Errorf("%s is not empty; remove it or choose another %s", dir, flag)
	}
	return err
}

// sourceName is the address of a repository without the scheme, the user and the password, or the
// name of its directory when it has no remote.
func sourceName(dir string) (name, address string, err error) {
	remote, err := git(dir, "config", "--default", "", "--get", "remote.origin.url")
	if err != nil {
		return "", "", err
	}
	if strings.Contains(remote, "://") {
		if u, err := url.Parse(remote); err == nil && u.Host != "" {
			name = strings.TrimSuffix(strings.Trim(u.Host+u.Path, "/"), ".git")
			return name, "https://" + name, nil
		}
	} else if host, file, found := strings.Cut(remote, ":"); found && !strings.Contains(host, "/") && len(host) > 1 {
		// The short form of ssh: user@host:path.
		name = host[strings.LastIndex(host, "@")+1:] + "/" + strings.TrimSuffix(strings.Trim(file, "/"), ".git")
		return name, "https://" + name, nil
	}
	top, err := git(dir, "rev-parse", "--show-toplevel")
	return filepath.Base(top), "", err
}

func readSource(dir string, freshDays int, leftOut map[string]int) (source, []sample, error) {
	head, err := git(dir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return source{}, nil, err
	}
	src := source{Commit: head}
	if src.Name, src.URL, err = sourceName(dir); err != nil {
		return src, nil, err
	}
	// Ages count from the newest commit, not from today, so a repeated run gives the same dataset.
	newest, err := git(dir, "log", "-1", "--no-show-signature", "--format=%cI", head)
	if err != nil {
		return src, nil, err
	}
	headTime, err := time.Parse(time.RFC3339, newest)
	if err != nil {
		return src, nil, err
	}
	freshFrom := headTime.AddDate(0, 0, -freshDays)
	tree, err := newTreeReader(dir, head)
	if err != nil {
		return src, nil, err
	}
	samples, err := readSamples(dir, src.Name, head, freshFrom, tree, leftOut)
	if err == nil {
		src.License, err = readLicense(tree)
	}
	return src, samples, errors.Join(err, tree.close())
}

func readSamples(
	dir, name, head string, freshFrom time.Time, tree *treeReader, leftOut map[string]int,
) ([]sample, error) {
	var samples []sample
	var failed error
	err := readHistory(dir, head, func(c commit) {
		message := cleanMessage(c.message)
		tests, sources := splitTests(c.files)
		for _, file := range c.files {
			language := languages[strings.ToLower(path.Ext(file.path))]
			if language == "" || failed != nil {
				continue
			}
			s := sample{
				ID:       fmt.Sprintf("%s@%.12s:%s", name, c.hash, file.path),
				Kind:     kindChange,
				Language: language, Source: name, Commit: c.hash, Date: c.time,
				Path: file.path, Message: message, Diff: file.diff,
			}
			switch {
			case isTest(file.path):
				s.Kind = kindTest
			case len(tests) > 0 && len(sources) > 0 && isFix(message):
				s.Kind, s.Tests = kindFix, tests
			}
			reason, err := judge(&s, freshFrom, tree)
			if err != nil {
				failed = err
			} else if reason != "" {
				leftOut[reason]++
			} else {
				samples = append(samples, s)
			}
		}
	})
	return samples, errors.Join(err, failed)
}

// judge sets the role of a sample, or says why it is left out.
//
// The rule: a change is stale when less than half of the lines it added are still in the same file
// at the newest commit. Later commits replaced it, so it would teach old habits. Of the others, a
// change is fresh when it is at most --fresh-days older than the newest commit, and replay when it
// is older.
func judge(s *sample, freshFrom time.Time, tree *treeReader) (leftOut string, err error) {
	size := len(s.Diff)
	texts := []string{s.Path, s.Message, s.Diff}
	for _, test := range s.Tests {
		size += len(test.Diff)
		texts = append(texts, test.Path, test.Diff)
	}
	added := addedLines(s.Diff)
	switch {
	case s.Message == "":
		return "no_message", nil
	case len(added) == 0:
		return "only_removes", nil
	case size > maxDiffBytes:
		return "too_large", nil
	case !utf8.ValidString(strings.Join(texts, "")):
		return "not_utf8", nil
	case hasSecret(texts...):
		return "secret", nil
	}
	alive, err := tree.survives(s.Path, added)
	switch {
	case err != nil:
		return "", err
	case !alive:
		return "stale", nil
	case s.Date.Before(freshFrom):
		s.Role = roleReplay
	default:
		s.Role = roleFresh
	}
	return "", nil
}

var (
	// trailers such as Signed-off-by and Co-authored-by name people and their addresses.
	trailer      = regexp.MustCompile(`(?im)^[a-z][a-z-]*-by:.*$\n?`)
	emailAddress = regexp.MustCompile(`[\w.+-]+@[\w-]+(?:\.[\w-]+)+`)
	fixWord      = regexp.MustCompile(`(?i)\b(?:fix(?:e[sd]|ing)?|bug|regression)\b`)
	testPath     = regexp.MustCompile(`(?i)(?:^|/)(?:[a-z]*tests?|__tests__|spec)/|(?:Tests?|Spec|[._-](?:test|spec))\.\w+$|(?:^|/)test_[^/]*$`)
)

func cleanMessage(message string) string {
	message = trailer.ReplaceAllString(strings.ReplaceAll(message, "\r\n", "\n"), "")
	return strings.TrimSpace(emailAddress.ReplaceAllString(message, "<email>"))
}

func isTest(file string) bool { return testPath.MatchString(file) }

// isFix looks at the first line only, where a commit says what it is.
func isFix(message string) bool {
	subject, _, _ := strings.Cut(message, "\n")
	return fixWord.MatchString(subject)
}

// splitTests returns the tests of a commit, and the other files that are code.
func splitTests(files []fileChange) (tests []testChange, sources []fileChange) {
	for _, file := range files {
		switch {
		case languages[strings.ToLower(path.Ext(file.path))] == "":
		case isTest(file.path):
			tests = append(tests, testChange{Path: file.path, Diff: file.diff})
		default:
			sources = append(sources, file)
		}
	}
	return tests, sources
}

// part is a share of the dataset with the samples that can fill it.
type part struct {
	name    string
	share   float64
	samples []sample
	count   int
}

// mix picks the largest set of samples that has the asked shares of Kotlin and of replay, newest
// first, and orders it so that every stretch of it has about the same shares.
func mix(all []sample, m *manifest) ([]sample, error) {
	parts := []*part{
		{name: "kotlin_fresh", share: m.KotlinRatio * (1 - m.Replay)},
		{name: "kotlin_replay", share: m.KotlinRatio * m.Replay},
		{name: "other_fresh", share: (1 - m.KotlinRatio) * (1 - m.Replay)},
		{name: "other_replay", share: (1 - m.KotlinRatio) * m.Replay},
	}
	for _, s := range all {
		at := 0
		if s.Language != "kotlin" {
			at += 2
		}
		if s.Role == roleReplay {
			at++
		}
		parts[at].samples = append(parts[at].samples, s)
	}
	size := math.Inf(1)
	if m.Limit > 0 {
		size = float64(m.Limit)
	}
	var empty []string
	for _, p := range parts {
		m.Available[p.name] = len(p.samples)
		if p.share <= 0 {
			continue
		}
		if len(p.samples) == 0 {
			empty = append(empty, p.name)
		}
		size = math.Min(size, float64(len(p.samples))/p.share)
		sort.Slice(p.samples, func(i, j int) bool {
			a, b := p.samples[i], p.samples[j]
			if !a.Date.Equal(b.Date) {
				return a.Date.After(b.Date)
			}
			return a.ID < b.ID
		})
	}
	if len(empty) > 0 {
		return nil, fmt.Errorf("no samples for %s, so the mix cannot be made (available: %v, left out: %v); "+
			"add a --repo or change --kotlin-ratio, --replay or --fresh-days", strings.Join(empty, " and "), m.Available, m.LeftOut)
	}
	// A small error of the division must not cost a sample.
	total := int(math.Floor(size + 1e-9))
	chosen := make([]sample, 0, total)
	for n := 1; n <= total; n++ {
		// The part that is furthest behind its share of the first n samples comes next.
		var next *part
		behind := math.Inf(-1)
		for _, p := range parts {
			if gap := p.share*float64(n) - float64(p.count); p.share > 0 && p.count < len(p.samples) && gap > behind+1e-9 {
				next, behind = p, gap
			}
		}
		chosen = append(chosen, next.samples[next.count])
		next.count++
	}
	for _, p := range parts {
		m.Mix[p.name] = p.count
	}
	return chosen, nil
}

func writeDataset(dir string, samples []sample, m manifest) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, samplesFile), func(e *json.Encoder) error {
		for _, s := range samples {
			if err := e.Encode(s); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	// Last, so a directory without a manifest is an interrupted run.
	return writeFile(filepath.Join(dir, manifestFile), func(e *json.Encoder) error {
		e.SetIndent("", "  ")
		return e.Encode(m)
	})
}

func writeFile(name string, write func(*json.Encoder) error) error {
	file, err := os.Create(name)
	if err != nil {
		return err
	}
	buffered := bufio.NewWriter(file)
	encoder := json.NewEncoder(buffered)
	encoder.SetEscapeHTML(false) // "<" and "&" are common in code
	return errors.Join(write(encoder), buffered.Flush(), file.Close())
}
