// Command k-sense is a minimal CLI for the K-sense project.
// Data collection, training, and evaluation are separate commands by design.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
)

const usage = `k-sense: Kotlin-specialized coding LLM tooling (planned)

Usage:
  k-sense collect [flags]   build a dataset from the history of --repo, with replay
  k-sense train   [flags]   run offline LoRA fine-tuning on a collected dataset
  k-sense eval    [flags]   evaluate an adapter; --deploy publishes it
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
	data := fs.String("data", "data/dataset", "collected dataset directory")
	model := fs.String("model", defaultModel, "base model name under models/")
	modelsDir := fs.String("models-dir", "models", "LFS-tracked models directory")
	ewc := fs.Bool("ewc", false, "enable Elastic Weight Consolidation")
	if err := parse(fs, args); err != nil {
		return err
	}
	path, err := modelStatus(*modelsDir, *model)
	if err != nil {
		return err
	}
	fmt.Printf("train: not implemented yet (data=%s model=%s ewc=%t)\n", *data, path, *ewc)
	return nil
}

func runEval(args []string) error {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	adapter := fs.String("adapter", "out/adapter", "LoRA adapter directory")
	deploy := fs.Bool("deploy", false, "publish the adapter after evaluation")
	if err := parse(fs, args); err != nil {
		return err
	}
	fmt.Printf("eval: not implemented yet (adapter=%s deploy=%t)\n", *adapter, *deploy)
	return nil
}
