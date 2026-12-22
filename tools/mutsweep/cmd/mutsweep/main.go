// Command mutsweep runs the mutation sweep from the module root. See package
// mutsweep.
//
// Exit codes of the built binary: 0 clean, 1 findings, 2 at least one package
// without a verdict. `go run` turns 2 into 1.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"

	"github.com/Sourcehaven-BV/rela/tools/mutsweep"
)

const dirPerm = 0o750

func main() {
	update := flag.Bool("update", false, "rewrite the baseline of the packages to what this sweep finds")
	shrink := flag.Bool("allow-shrink", false, "with -update: accept that many baseline entries are gone at once")
	out := flag.String("out", "", "directory for the reports, outside the module (default: a new temporary directory)")
	workers := flag.Int("workers", 2, "mutants tested at the same time")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code, err := run(ctx, *update, *shrink, *out, *workers, flag.Args())
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "mutsweep:", err)
	}
	os.Exit(code)
}

func run(ctx context.Context, update, shrink bool, out string, workers int, pkgs []string) (int, error) {
	var err error
	if out == "" {
		out, err = os.MkdirTemp("", "mutsweep-")
	} else {
		err = os.MkdirAll(out, dirPerm)
	}
	if err != nil {
		return mutsweep.ExitNoVerdict, err
	}
	if len(pkgs) == 0 {
		pkgs = mutsweep.Packages
	}
	defer fmt.Println("reports:", out)
	return mutsweep.Sweep{
		Mutate:       gremlins(workers),
		Root:         ".",
		BaselinePath: "tools/mutsweep/baseline.json",
		Out:          out,
		Log:          os.Stdout,
		Update:       update,
		AllowShrink:  shrink,
	}.Run(ctx, pkgs)
}

func gremlins(workers int) func(context.Context, string, string) error {
	return func(ctx context.Context, pkg, raw string) error {
		cmd := exec.CommandContext(ctx, "go", "tool", "-modfile=tools/mutsweep/gremlins/go.mod", "gremlins",
			"unleash", "./"+pkg,
			"--schemata", "--retry-timed-out", "--confirm-kills=1", "--timeout-min=30s",
			fmt.Sprintf("--workers=%d", workers), "--test-cpu=1",
			"--exclude-files", `^(.*/)?[a-z]+test/`,
			"--output-statuses=lctref", "--output", raw)
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		return cmd.Run()
	}
}
