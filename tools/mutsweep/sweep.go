package mutsweep

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Exit codes of a sweep.
const (
	ExitClean     = 0
	ExitFindings  = 1
	ExitNoVerdict = 2
)

const filePerm = 0o600

// Sweep is one run over some packages.
type Sweep struct {
	// Mutate runs gremlins on pkg and writes its JSON result to the file raw.
	Mutate func(ctx context.Context, pkg, raw string) error
	// Root is the module root.
	Root string
	// BaselinePath is the baseline file.
	BaselinePath string
	// Out is the directory for the reports.
	Out string
	// Log receives one line per package.
	Log io.Writer
	// Update rewrites the baseline; AllowShrink is for [Baseline.Accept].
	Update, AllowShrink bool
}

// Run sweeps pkgs and returns the exit code. One package without a verdict does
// not stop the others, and an update keeps the results of those that have one.
func (s Sweep) Run(ctx context.Context, pkgs []string) (int, error) {
	data, err := os.ReadFile(s.BaselinePath)
	if err != nil {
		return ExitNoVerdict, err
	}
	baseline, err := ParseBaseline(data)
	if err != nil {
		return ExitNoVerdict, err
	}
	code := ExitClean
	for _, pkg := range pkgs {
		pkg = strings.TrimSuffix(strings.TrimPrefix(pkg, "./"), "/")
		rep := s.sweep(ctx, pkg, baseline[pkg])
		if writeErr := s.write(rep); writeErr != nil {
			return ExitNoVerdict, writeErr
		}
		fmt.Fprintln(s.Log, rep.Summary())
		result := rep.exitCode()
		if s.Update {
			result = ExitClean
			if err = baseline.Accept(rep, s.AllowShrink); err != nil {
				fmt.Fprintln(s.Log, err)
				result = ExitNoVerdict
			}
		}
		code = max(code, result)
	}
	if !s.Update {
		return code, nil
	}
	text, err := json.MarshalIndent(baseline, "", "  ")
	if err != nil {
		return ExitNoVerdict, err
	}
	if err := os.WriteFile(s.BaselinePath, append(text, '\n'), filePerm); err != nil {
		return ExitNoVerdict, err
	}
	return code, nil
}

// exitCode is the code for a sweep of this package alone.
func (r Report) exitCode() int {
	switch r.Outcome {
	case Clean:
		return ExitClean
	case Findings:
		return ExitFindings
	case NoVerdict:
	}
	return ExitNoVerdict
}

// sweep mutates one package. Every failure becomes a report without a verdict.
func (s Sweep) sweep(ctx context.Context, pkg string, baseline []string) Report {
	rep, err := s.compare(ctx, pkg, baseline)
	if err != nil {
		return Report{Package: pkg, Outcome: NoVerdict, Reason: err.Error()}
	}
	return rep
}

func (s Sweep) compare(ctx context.Context, pkg string, baseline []string) (Report, error) {
	raw := filepath.Join(s.Out, slug(pkg)+".gremlins.json")
	if err := os.RemoveAll(raw); err != nil {
		return Report{}, err
	}
	if err := s.Mutate(ctx, pkg, raw); err != nil {
		return Report{}, fmt.Errorf("gremlins: %w", err)
	}
	data, err := os.ReadFile(raw)
	if err != nil {
		return Report{}, err
	}
	return Compare(pkg, data, baseline, os.DirFS(s.Root))
}

func (s Sweep) write(rep Report) error {
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	base := filepath.Join(s.Out, slug(rep.Package))
	if err := os.WriteFile(base+".json", data, filePerm); err != nil {
		return err
	}
	return os.WriteFile(base+".md", []byte(rep.Markdown()), filePerm)
}

func slug(pkg string) string { return strings.ReplaceAll(pkg, "/", "-") }
