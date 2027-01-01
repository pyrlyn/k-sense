// Command k-sense is a minimal CLI for the K-sense project.
// Data collection, training, and evaluation are separate commands by design.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

const usage = `k-sense: Kotlin-specialized coding LLM tooling (planned)

Usage:
  k-sense collect [flags]   build a dataset from the history of --repo, with replay
  k-sense train   [flags]   run offline LoRA fine-tuning on a collected dataset
  k-sense eval    [flags]   compare an adapter with its base model; --deploy publishes it
`

// usageError is a command line that parses but makes no sense. It exits with 2, like an invalid flag.
type usageError string

func (e usageError) Error() string { return string(e) }

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "collect":
		err = runCollect(args)
	case "train":
		err = runTrain(args)
	case "eval":
		err = runEval(args)
	case "-h", "--help", "help":
		fmt.Print(usage)
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		if errors.As(err, new(usageError)) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

// parse reads the flags of a command, which takes no other arguments.
func parse(fs *flag.FlagSet, args []string) error {
	_ = fs.Parse(args) // flag.ExitOnError: an invalid flag exits with 2 here
	if fs.NArg() > 0 {
		return usageError(fmt.Sprintf("unexpected argument %q; %s takes flags only", fs.Arg(0), fs.Name()))
	}
	return nil
}

// checkShare rejects a value of flag name outside 0 to 1, including NaN.
func checkShare(name string, v float64) error {
	if v >= 0 && v <= 1 {
		return nil
	}
	return usageError(fmt.Sprintf("--%s must be between 0 and 1, got %v", name, v))
}

func runCollect(args []string) error {
	fs := flag.NewFlagSet("collect", flag.ExitOnError)
	out := fs.String("out", "data/dataset", "output dataset directory")
	ratio := fs.Float64("kotlin-ratio", 0.8, "share of Kotlin samples, 0 to 1")
	replay := fs.Float64("replay", 0.2, "share of old (replay) data per batch, 0 to 1")
	freshDays := fs.Int("fresh-days", 365, "a change is fresh up to this many days before the newest commit")
	limit := fs.Int("limit", 0, "largest number of samples, 0 for no limit")
	var repos []string
	fs.Func("repo", "local clone to read the history of; repeat it for more than one", func(dir string) error {
		repos = append(repos, dir)
		return nil
	})
	model := fs.String("model", defaultModel, "model name under models/")
	modelsDir := fs.String("models-dir", "models", "LFS-tracked models directory")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := checkShare("kotlin-ratio", *ratio); err != nil {
		return err
	}
	if err := checkShare("replay", *replay); err != nil {
		return err
	}
	if *freshDays < 0 || *limit < 0 {
		return usageError("--fresh-days and --limit must not be negative")
	}
	if len(repos) == 0 {
		return usageError("collect needs at least one --repo with a local clone to read")
	}
	if _, err := modelStatus(*modelsDir, *model); err != nil {
		return err
	}
	m, err := collect(collectOptions{
		repos: repos, out: *out, model: *model, kotlinRatio: *ratio, replay: *replay,
		freshDays: *freshDays, limit: *limit,
	})
	if err != nil {
		return err
	}
	for _, s := range m.Sources {
		if s.License.SPDX == unknownLicense {
			fmt.Fprintf(os.Stderr, "warning: no known license in %s; check that you may train on it\n", s.Name)
		}
	}
	fmt.Printf("collect: %d samples in %s %v; left out: %v\n", m.Samples, *out, m.Mix, m.LeftOut)
	return nil
}

func runTrain(args []string) error {
	fs := flag.NewFlagSet("train", flag.ExitOnError)
	var o trainOptions
	fs.StringVar(&o.data, "data", "data/dataset", "collected dataset directory")
	fs.StringVar(&o.model, "model", defaultModel, "base model name under models/")
	modelsDir := fs.String("models-dir", "models", "LFS-tracked models directory")
	fs.StringVar(&o.out, "out", "out/adapter", "output adapter directory")
	fs.StringVar(&o.axolotl, "axolotl", "axolotl", "the Axolotl program, which does the training")
	fs.BoolVar(&o.dryRun, "dry-run", false, "write the training data and the config, and train nothing")
	ewc := fs.Bool("ewc", false, "enable Elastic Weight Consolidation (not implemented yet)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *ewc {
		return errors.New("--ewc is not implemented yet: Axolotl has no setting for it")
	}
	path, present, err := resolveModel(*modelsDir, o.model)
	if err != nil {
		return err
	}
	if !present {
		missing := fmt.Sprintf("no weights in %s; %s", path, fetchHint(path))
		if !o.dryRun {
			return errors.New(missing + ", or pass --dry-run")
		}
		fmt.Fprintln(os.Stderr, "warning:", missing)
	}
	o.base = path
	used, err := train(o)
	if err != nil {
		return err
	}
	if o.dryRun {
		fmt.Printf("train: dry run, %d samples and the config are in %s; nothing was trained\n", used.Manifest.Samples, o.out)
		return nil
	}
	fmt.Printf("train: the adapter of %d samples is in %s\n", used.Manifest.Samples, o.out)
	return nil
}

func runEval(args []string) error {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	var o evalOptions
	fs.StringVar(&o.benchmark, "benchmark", "", "JSON file with the tasks (required)")
	fs.StringVar(&o.judge, "judge", "", "program that runs the tests of a task on an answer (required)")
	fs.StringVar(&o.endpoint, "endpoint", "http://localhost:8000/v1", "OpenAI-compatible server with both models")
	fs.StringVar(&o.base, "base", defaultModel, "name the server gives the base model")
	fs.StringVar(&o.tuned, "tuned", "k-sense", "name the server gives the base model with the adapter")
	fs.StringVar(&o.adapter, "adapter", "out/adapter", "LoRA adapter directory")
	out := fs.String("out", "out/eval.json", "result file")
	deploy := fs.Bool("deploy", false, "publish the adapter when it is better at Kotlin and no worse elsewhere")
	publishTo := fs.String("publish-to", "out/published", "directory for --deploy")
	if err := parse(fs, args); err != nil {
		return err
	}
	if o.benchmark == "" || o.judge == "" {
		return usageError("eval needs --benchmark with the tasks and --judge with the program that checks an answer")
	}
	if o.base == o.tuned {
		return usageError("--base and --tuned name the same model")
	}
	if *deploy {
		if err := checkOutput(*publishTo, "--publish-to"); err != nil {
			return err
		}
	}
	e, err := evaluate(context.Background(), o)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	if err := writeEvaluation(*out, e); err != nil {
		return err
	}
	fmt.Printf("eval: %s %s, solved by the base model and by the adapter: Kotlin %d and %d of %d, other languages %d and %d of %d; see %s\n",
		e.Benchmark.Name, e.Benchmark.Version, e.Kotlin.Base, e.Kotlin.Adapter, e.Kotlin.Tasks,
		e.Other.Base, e.Other.Adapter, e.Other.Tasks, *out)
	if !*deploy {
		return nil
	}
	if err := e.verdict(); err != nil {
		return fmt.Errorf("not published: %w", err)
	}
	if err := publish(o.adapter, *publishTo, e); err != nil {
		return fmt.Errorf("not published: %w", err)
	}
	fmt.Printf("eval: published in %s\n", *publishTo)
	return nil
}
