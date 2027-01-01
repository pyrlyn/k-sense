package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	evalFormat = 1
	// maxAnswerBytes bounds what is read of one reply of the server.
	maxAnswerBytes = 8 << 20
	answerTimeout  = 10 * time.Minute
	judgeTimeout   = 5 * time.Minute

	adapterConfig  = "adapter_config.json"
	adapterWeights = "adapter_model.safetensors"
	resultFile     = "eval.json"
)

// benchmark is a set of tasks with a name and a version, which go into the result.
type benchmark struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Tasks   []task `json:"tasks"`
}

type task struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Prompt   string `json:"prompt"`
	// Tests go to the judge as they are. The models do not see them.
	Tests string `json:"tests"`
}

type evalOptions struct {
	benchmark, judge, endpoint string
	base, tuned                string
	adapter                    string
}

// score counts the solved tasks of one group of languages.
type score struct {
	Tasks   int `json:"tasks"`
	Base    int `json:"base"`
	Adapter int `json:"adapter"`
}

type taskResult struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Base     bool   `json:"base"`
	Adapter  bool   `json:"adapter"`
}

// evaluation is the result file: what was measured, with what, and the scores.
type evaluation struct {
	Format    int `json:"format"`
	Benchmark struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		SHA256  string `json:"sha256"`
	} `json:"benchmark"`
	Base  string `json:"base"`
	Tuned string `json:"tuned"`
	// AdapterSHA256 is the hash of the adapter's weights.
	AdapterSHA256 string       `json:"adapter_sha256"`
	Kotlin        score        `json:"kotlin"`
	Other         score        `json:"other"`
	Results       []taskResult `json:"results"`
}

// verdict says why the adapter must not be published, or returns nil.
func (e evaluation) verdict() error {
	if e.Kotlin.Adapter <= e.Kotlin.Base {
		return fmt.Errorf("the adapter is not better at Kotlin: it solved %d of %d tasks, the base model %d",
			e.Kotlin.Adapter, e.Kotlin.Tasks, e.Kotlin.Base)
	}
	if e.Other.Adapter < e.Other.Base {
		return fmt.Errorf("the adapter lost general coding skill: outside Kotlin it solved %d of %d tasks, the base model %d",
			e.Other.Adapter, e.Other.Tasks, e.Other.Base)
	}
	return nil
}

// evaluate asks the base model and the adapter for an answer to every task, and lets the judge
// decide. Any failure of the server or the judge ends the run: a guess would be a wrong score.
func evaluate(ctx context.Context, o evalOptions) (evaluation, error) {
	e := evaluation{Format: evalFormat, Base: o.base, Tuned: o.tuned}
	b, hash, err := readBenchmark(o.benchmark)
	if err != nil {
		return e, err
	}
	e.Benchmark.Name, e.Benchmark.Version, e.Benchmark.SHA256 = b.Name, b.Version, hash
	if e.AdapterSHA256, err = checkAdapter(o.adapter); err != nil {
		return e, err
	}
	judge, err := exec.LookPath(o.judge)
	if err == nil {
		judge, err = filepath.Abs(judge) // it runs in a directory of its own
	}
	if err != nil {
		return e, fmt.Errorf("the judge: %w", err)
	}
	for _, t := range b.Tasks {
		r := taskResult{ID: t.ID, Language: t.Language}
		for _, side := range []struct {
			model  string
			solved *bool
		}{{o.base, &r.Base}, {o.tuned, &r.Adapter}} {
			text, err := ask(ctx, o.endpoint, side.model, t.Prompt)
			if err != nil {
				return e, fmt.Errorf("task %s, model %s: %w", t.ID, side.model, err)
			}
			if *side.solved, err = solves(ctx, judge, t, codeOf(text)); err != nil {
				return e, fmt.Errorf("task %s, model %s: %w", t.ID, side.model, err)
			}
		}
		group := &e.Other
		if t.Language == "kotlin" {
			group = &e.Kotlin
		}
		group.add(r)
		e.Results = append(e.Results, r)
	}
	return e, nil
}

func (s *score) add(r taskResult) {
	s.Tasks++
	if r.Base {
		s.Base++
	}
	if r.Adapter {
		s.Adapter++
	}
}

// readBenchmark reads the tasks and the hash of the file they are in.
func readBenchmark(name string) (benchmark, string, error) {
	var b benchmark
	data, err := os.ReadFile(name)
	if err != nil {
		return b, "", err
	}
	if err := json.Unmarshal(data, &b); err != nil {
		return b, "", fmt.Errorf("%s: %w", name, err)
	}
	if b.Name == "" || b.Version == "" {
		return b, "", fmt.Errorf("%s needs a name and a version, which go into the result", name)
	}
	ids, kotlin := map[string]bool{}, 0
	for i, t := range b.Tasks {
		if t.ID == "" || t.Language == "" || t.Prompt == "" || t.Tests == "" {
			return b, "", fmt.Errorf("%s: task %d needs an id, a language, a prompt and tests", name, i+1)
		}
		if ids[t.ID] {
			return b, "", fmt.Errorf("%s has two tasks %s", name, t.ID)
		}
		ids[t.ID] = true
		if t.Language == "kotlin" {
			kotlin++
		}
	}
	if kotlin == 0 || kotlin == len(b.Tasks) {
		return b, "", fmt.Errorf("%s needs Kotlin tasks and tasks in other languages, to show that general skill was kept", name)
	}
	sum := sha256.Sum256(data)
	return b, hex.EncodeToString(sum[:]), nil
}

// ask gets one answer from an OpenAI-compatible server.
func ask(ctx context.Context, endpoint, model, prompt string) (string, error) {
	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	body, err := json.Marshal(struct {
		Model       string    `json:"model"`
		Messages    []message `json:"messages"`
		Temperature float64   `json:"temperature"` // 0: the same model gives the same answer
	}{model, []message{{"user", prompt}}, 0})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	address := strings.TrimSuffix(endpoint, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxAnswerBytes))
	if err != nil {
		return "", err
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the server answered %s: %.300s", res.Status, data)
	}
	var reply struct {
		Choices []struct {
			Message message `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return "", fmt.Errorf("the server's answer: %w", err)
	}
	if len(reply.Choices) == 0 {
		return "", errors.New("the server's answer has no choices")
	}
	return reply.Choices[0].Message.Content, nil
}

var fence = regexp.MustCompile("(?s)```[^\n]*\n(.*?)```")

// codeOf returns the first fenced block of an answer, or the whole answer when it has none.
func codeOf(answer string) string {
	if block := fence.FindStringSubmatch(answer); block != nil {
		return block[1]
	}
	return answer
}

// solves runs the judge in a new directory that holds the files `answer` and `tests`, with the
// language as its argument. It exits with 0 when the tests pass and with 1 when they do not.
func solves(ctx context.Context, judge string, t task, code string) (bool, error) {
	dir, err := os.MkdirTemp("", "k-sense-eval-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	for name, text := range map[string]string{"answer": code, "tests": t.Tests} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return false, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, judgeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, judge, t.Language)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second // what the answer started may keep the output open
	out, err := cmd.CombinedOutput()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return false, nil // an answer that never ends does not pass
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("the judge failed: %w: %.300s", err, bytes.TrimSpace(out))
	}
	return true, nil
}

// checkAdapter makes sure that dir holds a LoRA adapter in the PEFT layout, which vLLM and other
// OpenAI-compatible servers load, and returns the hash of its weights.
func checkAdapter(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, adapterConfig))
	if err != nil {
		return "", fmt.Errorf("no adapter: %w", err)
	}
	var config struct {
		Type string `json:"peft_type"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return "", fmt.Errorf("%s: %w", filepath.Join(dir, adapterConfig), err)
	}
	if config.Type != "LORA" {
		return "", fmt.Errorf("%s has the peft_type %q, want LORA", filepath.Join(dir, adapterConfig), config.Type)
	}
	name := filepath.Join(dir, adapterWeights)
	f, err := os.Open(name)
	if err != nil {
		return "", fmt.Errorf("no adapter: %w", err)
	}
	defer f.Close()
	hash := sha256.New()
	in := io.TeeReader(f, hash)
	if err := checkSafetensors(in); err != nil {
		return "", fmt.Errorf("%s is not a safetensors file: %w", name, err)
	}
	if _, err := io.Copy(io.Discard, in); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// checkSafetensors reads the header: its length as 8 bytes, then the tensors as a JSON object.
func checkSafetensors(r io.Reader) error {
	const maxHeader = 100 << 20 // the limit of the format
	var size uint64
	if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
		return err
	}
	if size > maxHeader {
		return errors.New("its header is too long")
	}
	header, err := io.ReadAll(io.LimitReader(r, int64(size)))
	if err != nil {
		return err
	}
	var tensors map[string]json.RawMessage
	if err := json.Unmarshal(header, &tensors); err != nil {
		return err
	}
	delete(tensors, "__metadata__")
	if len(tensors) == 0 {
		return errors.New("it has no tensors")
	}
	return nil
}

// publish copies the adapter to dir, with the evaluation that allowed it. The result file is
// written last, so a directory without it is an interrupted copy.
func publish(adapter, dir string, e evaluation) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range []string{adapterConfig, adapterWeights} {
		if err := copyFile(filepath.Join(adapter, name), filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	// Only an adapter that train made has a record.
	record := filepath.Join(adapter, recordFile)
	if err := copyFile(record, filepath.Join(dir, recordFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	copied, err := checkAdapter(dir)
	if err != nil {
		return err
	}
	if copied != e.AdapterSHA256 {
		return errors.New("the adapter changed during the evaluation")
	}
	return writeEvaluation(filepath.Join(dir, resultFile), e)
}

func writeEvaluation(name string, e evaluation) error {
	return writeFile(name, func(out *json.Encoder) error {
		out.SetIndent("", "  ")
		return out.Encode(e)
	})
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
