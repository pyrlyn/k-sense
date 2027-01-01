package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// testRepo is a git repository with a made-up history.
type testRepo struct {
	t   *testing.T
	dir string
	day time.Time
}

func newTestRepo(t *testing.T) *testRepo {
	t.Helper()
	r := &testRepo{t: t, dir: filepath.Join(t.TempDir(), "app"), day: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r.git("init", "--quiet")
	r.commit("chore: start", map[string]string{"LICENSE": "Apache License\nVersion 2.0, January 2004\n", "Big.kt": "val imported = 1\n"})
	return r
}

func (r *testRepo) git(args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	stamp := r.day.Format(time.RFC3339)
	// No settings of the machine, such as signing, and the same hashes each time.
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.test", "GIT_AUTHOR_DATE="+stamp,
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.test", "GIT_COMMITTER_DATE="+stamp)
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// commit writes the files one day after the commit before.
func (r *testRepo) commit(message string, files map[string]string) {
	r.t.Helper()
	for name, text := range files {
		file := filepath.Join(r.dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	r.day = r.day.AddDate(0, 0, 1)
	r.git("add", "--all")
	r.git("commit", "--quiet", "--message", message)
}

// history is a repository with enough samples for the default mix: 20 old and 20 new changes of
// Kotlin, and 5 and 5 of other languages.
func history(t *testing.T) string {
	t.Helper()
	r := newTestRepo(t)
	for _, age := range []string{"old", "new"} {
		for i := range 20 {
			r.commit(fmt.Sprintf("feat: %s %d", age, i), map[string]string{
				fmt.Sprintf("src/%s%d.kt", age, i): fmt.Sprintf("fun %s%d() = %d\n", age, i, i)})
		}
		for i := range 5 {
			r.commit(fmt.Sprintf("feat: %s rust %d", age, i), map[string]string{
				fmt.Sprintf("src/%s%d.rs", age, i): fmt.Sprintf("fn %s%d() {}\n", age, i)})
		}
		r.day = r.day.AddDate(2, 0, 0)
	}
	r.day = r.day.AddDate(-2, 0, 0)
	return r.dir
}

func options(out string, repos ...string) collectOptions {
	return collectOptions{repos: repos, out: out, model: defaultModel, kotlinRatio: 0.8, replay: 0.2, freshDays: 365}
}

// run collects into a new directory and reads the dataset back from its files.
func run(t *testing.T, change func(*collectOptions), repos ...string) ([]sample, manifest) {
	t.Helper()
	o := options(filepath.Join(t.TempDir(), "dataset"), repos...)
	if change != nil {
		change(&o)
	}
	if _, err := collect(o); err != nil {
		t.Fatal(err)
	}
	var m manifest
	text, err := os.ReadFile(filepath.Join(o.out, manifestFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(text, &m); err != nil {
		t.Fatal(err)
	}
	text, err = os.ReadFile(filepath.Join(o.out, samplesFile))
	if err != nil {
		t.Fatal(err)
	}
	var samples []sample
	for _, line := range strings.Split(strings.TrimSpace(string(text)), "\n") {
		var s sample
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			t.Fatalf("%v in %s", err, line)
		}
		samples = append(samples, s)
	}
	return samples, m
}

// everything takes all fresh Kotlin samples, for tests that look at single samples.
func everything(o *collectOptions) { o.kotlinRatio, o.replay = 1, 0 }

func byPath(t *testing.T, samples []sample, path string) sample {
	t.Helper()
	for _, s := range samples {
		if s.Path == path {
			return s
		}
	}
	t.Fatalf("no sample for %s in %v", path, samples)
	return sample{}
}

func TestMixFollowsTheRatios(t *testing.T) {
	repo := history(t)
	cases := []struct {
		name           string
		kotlin, replay float64
		limit          int
		want           map[string]int
	}{
		// 20 old changes in other languages would be needed for more than 25 samples of this mix.
		{"defaults", 0.8, 0.2, 0, map[string]int{"kotlin_fresh": 20, "kotlin_replay": 5, "other_fresh": 5, "other_replay": 1}},
		{"limit", 0.8, 0.2, 25, map[string]int{"kotlin_fresh": 16, "kotlin_replay": 4, "other_fresh": 4, "other_replay": 1}},
		{"only fresh Kotlin", 1, 0, 0, map[string]int{"kotlin_fresh": 20, "kotlin_replay": 0, "other_fresh": 0, "other_replay": 0}},
		{"only replay", 0.5, 1, 0, map[string]int{"kotlin_fresh": 0, "kotlin_replay": 5, "other_fresh": 0, "other_replay": 5}},
		{"no Kotlin", 0, 0.5, 0, map[string]int{"kotlin_fresh": 0, "kotlin_replay": 0, "other_fresh": 5, "other_replay": 5}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			samples, m := run(t, func(o *collectOptions) { o.kotlinRatio, o.replay, o.limit = c.kotlin, c.replay, c.limit }, repo)
			if !reflect.DeepEqual(m.Mix, c.want) {
				t.Errorf("mix %v, want %v", m.Mix, c.want)
			}
			kotlin, replay := 0, 0
			for at, s := range samples {
				if s.Language == "kotlin" {
					kotlin++
				}
				if s.Role == roleReplay {
					replay++
				}
				// Two parts make up each share, so it can be off by almost two samples.
				n := float64(at + 1)
				if d := float64(kotlin) - c.kotlin*n; d > 2 || d < -2 {
					t.Errorf("%d of the first %v samples are Kotlin", kotlin, n)
				}
				if d := float64(replay) - c.replay*n; d > 2 || d < -2 {
					t.Errorf("%d of the first %v samples are replay", replay, n)
				}
			}
			if kotlin != c.want["kotlin_fresh"]+c.want["kotlin_replay"] || replay != c.want["kotlin_replay"]+c.want["other_replay"] {
				t.Errorf("the samples have %d Kotlin and %d replay, unlike %v", kotlin, replay, c.want)
			}
		})
	}
}

func TestMixThatCannotBeMade(t *testing.T) {
	r := newTestRepo(t)
	r.commit("feat: only Kotlin", map[string]string{"A.kt": "val a = 1\n"})
	out := filepath.Join(t.TempDir(), "dataset")
	_, err := collect(options(out, r.dir))
	if err == nil || !strings.Contains(err.Error(), "kotlin_replay and other_fresh and other_replay") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("a failed run left %s: %v", out, err)
	}
}

func TestFreshReplayAndStale(t *testing.T) {
	r := newTestRepo(t)
	r.commit("feat: old and kept", map[string]string{"Kept.kt": "val kept = 1\nval alsoKept = 2\n"})
	r.commit("feat: old and replaced", map[string]string{"Api.kt": "fun call() = runBlocking {}\nfun more() = 1\nfun rest() = 2\n"})
	r.commit("feat: half replaced", map[string]string{"Half.kt": "val a = 1\nval b = 2\n"})
	r.commit("feat: gone", map[string]string{"Gone.kt": "val gone = 1\n"})
	r.day = r.day.AddDate(0, 0, 100)
	r.commit("feat: at the edge", map[string]string{"Edge.kt": "val edge = 1\n"})
	r.day = r.day.AddDate(0, 0, 363)
	if err := os.Remove(filepath.Join(r.dir, "Gone.kt")); err != nil {
		t.Fatal(err)
	}
	r.commit("feat: the new way", map[string]string{"Api.kt": "suspend fun call() {}\nfun more() = 2\nfun rest() = 2\n", "Half.kt": "val a = 1\nval b = 3\n"})
	r.commit("feat: reindent", map[string]string{"Kept.kt": "  val kept = 1\n  val alsoKept = 2\n"})

	roles := map[string]string{}
	leftOut := map[string]int{}
	_, samples, err := readSource(r.dir, 365, leftOut)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range samples {
		subject, _, _ := strings.Cut(s.Message, "\n")
		roles[subject+" "+s.Path] = s.Role
	}
	want := map[string]string{
		"feat: old and kept Kept.kt":  roleReplay,
		"feat: half replaced Half.kt": roleReplay,
		"feat: at the edge Edge.kt":   roleFresh,
		"feat: the new way Api.kt":    roleFresh,
		"feat: the new way Half.kt":   roleFresh,
		"feat: reindent Kept.kt":      roleFresh,
	}
	if !reflect.DeepEqual(roles, want) {
		t.Errorf("roles %v, want %v", roles, want)
	}
	if want := map[string]int{"stale": 2}; !reflect.DeepEqual(leftOut, want) {
		t.Errorf("left out %v, want %v", leftOut, want)
	}
	// With a longer window the old change is fresh, but the replaced one is still stale.
	_, samples, err = readSource(r.dir, 1000, map[string]int{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range samples {
		if s.Role != roleFresh || strings.Contains(s.Message, "old and replaced") {
			t.Errorf("unexpected %s sample of %q", s.Role, s.Message)
		}
	}
}

func TestSampleOfAFixHoldsItsTest(t *testing.T) {
	r := newTestRepo(t)
	r.commit("feat: add", map[string]string{"src/main/Sum.kt": "fun sum(a: Int, b: Int) =\n    a - b\n"})
	r.commit("fix: add the numbers\n\nReported by bob@example.test.\n\nSigned-off-by: Ada <ada@example.test>\nCo-authored-by: Bob <bob@example.test>", map[string]string{
		"src/main/Sum.kt":     "fun sum(a: Int, b: Int) =\n    a + b\n",
		"src/test/SumTest.kt": "fun adds() = check(sum(1, 2) == 3)\n",
		"notes.md":            "not code\n",
	})
	samples, m := run(t, everything, r.dir)
	fix := byPath(t, samples, "src/main/Sum.kt")
	if fix.Kind != kindFix || len(fix.Tests) != 1 || fix.Tests[0].Path != "src/test/SumTest.kt" ||
		!strings.Contains(fix.Tests[0].Diff, "+fun adds() = check(sum(1, 2) == 3)\n") {
		t.Errorf("the fix is %+v", fix)
	}
	if want := "@@ -1,2 +1,2 @@\n fun sum(a: Int, b: Int) =\n-    a - b\n+    a + b\n"; fix.Diff != want {
		t.Errorf("diff %q, want %q", fix.Diff, want)
	}
	if want := "fix: add the numbers\n\nReported by <email>."; fix.Message != want {
		t.Errorf("message %q, want %q", fix.Message, want)
	}
	if test := byPath(t, samples, "src/test/SumTest.kt"); test.Kind != kindTest || test.Tests != nil {
		t.Errorf("the test is %+v", test)
	}
	// The first version has one of its two lines left, and the import of the start commit is no change.
	if m.Samples != 3 || m.Available["kotlin_fresh"] != 3 {
		t.Errorf("manifest %+v", m)
	}
}

func TestSecretsStayOut(t *testing.T) {
	// Put together here, so that no scanner takes this file for a leak.
	secrets := map[string]string{
		"private key":  "-----BEGIN RSA PRIVATE " + "KEY-----",
		"AWS":          "AKIA" + strings.Repeat("A1", 8),
		"GitHub":       "ghp" + "_" + strings.Repeat("a1", 18),
		"GitLab":       "glpat" + "-" + strings.Repeat("a1", 10),
		"Slack":        "xoxb" + "-" + strings.Repeat("12", 6),
		"Google":       "AIza" + strings.Repeat("a", 35),
		"npm":          "npm" + "_" + strings.Repeat("a1", 18),
		"live key":     "sk" + "_live_" + strings.Repeat("a1", 8),
		"JWT":          "eyJ" + strings.Repeat("a", 10) + ".eyJ" + strings.Repeat("b", 10) + "." + strings.Repeat("c", 10),
		"URL":          "https://me:" + "hunter22@example.test/x",
		"named":        `val dbPassword: String = "` + `correct-horse"`,
		"named in map": `"api_key": "` + `0123456789"`,
	}
	for name, secret := range secrets {
		t.Run(name, func(t *testing.T) {
			for where, s := range map[string]sample{
				"diff":    {Message: "feat: x", Diff: "@@ -0,0 +1 @@\n+// " + secret + "\n"},
				"removed": {Message: "feat: x", Diff: "@@ -1 +1 @@\n-" + secret + "\n+val x = 1\n"},
				"message": {Message: "feat: x\n\n" + secret, Diff: "@@ -0,0 +1 @@\n+val x = 1\n"},
				"test":    {Message: "fix: x", Diff: "@@ -0,0 +1 @@\n+val x = 1\n", Tests: []testChange{{Diff: "+" + secret}}},
			} {
				if reason, err := judge(&s, time.Time{}, nil); reason != "secret" || err != nil {
					t.Errorf("in the %s: left out for %q, %v", where, reason, err)
				}
			}
		})
	}
	for _, code := range []string{
		`val token = readToken()`, `val password = System.getenv("DB_PASSWORD")`, `tokens: ["a", "b"]`,
		`https://example.test:8080/a@b`, `postgres://$USER:$PASSWORD@host/db`, `fun parseToken(text: String)`,
	} {
		if hasSecret(code) {
			t.Errorf("%s is no secret", code)
		}
	}
}

func TestSecretNeverReachesTheFiles(t *testing.T) {
	r := newTestRepo(t)
	secret := "ghp" + "_" + strings.Repeat("z9", 18)
	r.commit("feat: ok", map[string]string{"Ok.kt": "val ok = 1\n"})
	r.commit("feat: leak", map[string]string{"Leak.kt": "val leak = \"" + secret + "\"\n"})
	r.git("remote", "add", "origin", "https://me:"+secret+"@example.test/org/app.git")
	out := filepath.Join(t.TempDir(), "dataset")
	o := options(out, r.dir)
	everything(&o)
	m, err := collect(o)
	if err != nil {
		t.Fatal(err)
	}
	if m.LeftOut["secret"] != 1 || m.Samples != 1 {
		t.Errorf("manifest %+v", m)
	}
	for _, name := range []string{samplesFile, manifestFile} {
		text, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range []string{secret, "ada@example.test", "Ada", r.dir} {
			if strings.Contains(string(text), private) {
				t.Errorf("%s holds %q", name, private)
			}
		}
	}
}

func TestSourcesAndLicenses(t *testing.T) {
	r := newTestRepo(t)
	r.commit("feat: a", map[string]string{"A.kt": "val a = 1\n"})
	for remote, want := range map[string]source{
		"":                                    {Name: "app"},
		"/somewhere/on/disk":                  {Name: "app"},
		"file:///somewhere/on/disk":           {Name: "app"},
		"https://u:p4ss@example.test/o/a.git": {Name: "example.test/o/a", URL: "https://example.test/o/a"},
		"git@example.test:o/a.git":            {Name: "example.test/o/a", URL: "https://example.test/o/a"},
	} {
		r.git("config", "remote.origin.url", remote)
		_, m := run(t, everything, r.dir)
		got := m.Sources[0]
		if got.Name != want.Name || got.URL != want.URL {
			t.Errorf("remote %q gives %q and %q", remote, got.Name, got.URL)
		}
		if got.License.SPDX != "Apache-2.0" || got.License.File != "LICENSE" || len(got.License.SHA256) != 64 || !commitHash.MatchString(got.Commit) {
			t.Errorf("source %+v", got)
		}
	}
	r.commit("chore: own terms", map[string]string{"LICENSE": "Ask me first.\n"})
	if _, m := run(t, everything, r.dir); m.Sources[0].License.SPDX != unknownLicense || m.Sources[0].License.SHA256 == "" {
		t.Errorf("license %+v", m.Sources[0].License)
	}
	for file, want := range map[string]string{"": unknownLicense, "MIT License\n\nPermission is hereby granted, free of charge, to any person\nobtaining a copy ... The above copyright notice and this\npermission notice shall be included": "MIT"} {
		if got := identifyLicense(file); got != want {
			t.Errorf("license %q of %q", got, file)
		}
	}
}

func TestOddFilesAndSettings(t *testing.T) {
	r := newTestRepo(t)
	r.git("config", "diff.noprefix", "true")
	r.git("config", "color.ui", "always")
	r.git("config", "diff.external", "false")
	r.commit("feat: text that looks like a patch\n\ndiff --git a/x.kt b/x.kt\n+++ b/x.kt\n@@ -1 +1 @@", map[string]string{
		"with space.kt": "+++ b/fake.kt\ndiff --git a/fake.kt b/fake.kt\n@@ fake\n",
		"Größe.kt":      "val größe = 1",
		"late.kt":       strings.Repeat("// text\n", 2000) + "val nul = \"\x00\"\n",
		"Latin.kt":      "val caf\xe9 = 1\n",
		"image.png":     "\x00\x01",
		"Huge.kt":       strings.Repeat("val x = 1\n", 4000),
	})
	r.commit("feat: next", map[string]string{"Next.kt": "val next = 1\n"})
	samples, m := run(t, everything, r.dir)
	var paths []string
	for _, s := range samples {
		paths = append(paths, s.Path)
	}
	if want := []string{"Next.kt", "Größe.kt", "late.kt", "with space.kt"}; !reflect.DeepEqual(paths, want) {
		t.Errorf("paths %q, want %q", paths, want)
	}
	if want := map[string]int{"too_large": 1, "not_utf8": 1}; !reflect.DeepEqual(m.LeftOut, want) {
		t.Errorf("left out %v, want %v", m.LeftOut, want)
	}
	if got, want := byPath(t, samples, "with space.kt").Diff, "@@ -0,0 +1,3 @@\n++++ b/fake.kt\n+diff --git a/fake.kt b/fake.kt\n+@@ fake\n"; got != want {
		t.Errorf("diff %q, want %q", got, want)
	}
}

func TestSameInputGivesSameFiles(t *testing.T) {
	repo := history(t)
	var texts [2]string
	for i := range texts {
		out := filepath.Join(t.TempDir(), "dataset")
		if _, err := collect(options(out, repo)); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{samplesFile, manifestFile} {
			text, err := os.ReadFile(filepath.Join(out, name))
			if err != nil {
				t.Fatal(err)
			}
			texts[i] += string(text)
		}
		if _, err := collect(options(out, repo)); err == nil || !strings.Contains(err.Error(), "not empty") {
			t.Errorf("a second run into the same directory gives %v", err)
		}
	}
	if texts[0] != texts[1] {
		t.Error("two runs differ")
	}
}

func TestBadSources(t *testing.T) {
	repo := history(t)
	for name, c := range map[string]struct {
		repos []string
		want  string
	}{
		"missing":       {[]string{filepath.Join(t.TempDir(), "nowhere")}, "nowhere"},
		"no repository": {[]string{t.TempDir()}, "git rev-parse"},
		"twice":         {[]string{repo, repo}, "counts once"},
	} {
		if _, err := collect(options(filepath.Join(t.TempDir(), "dataset"), c.repos...)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
