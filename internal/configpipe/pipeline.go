// Package configpipe builds a project's configuration as an ordered pipeline
// of steps over a set of config files (FEAT-39K5JBN).
//
// The first step is the host: the project's own files. Later steps (model
// packages) change the set. After each step the pipeline diffs the set with
// the state before it and classifies every change with [configtree.Diff], so
// tooling can show what each step did and which step wrote a path.
package configpipe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/configtree"
)

// Trust says whether a step's changes are only reported or also gated.
type Trust string

// The trust levels of a step. The host's own files are trusted; a step
// another author supplies is gated.
const (
	Trusted Trust = "trusted"
	Gated   Trust = "gated"
)

// A Step changes the config file set.
type Step interface {
	Name() string
	Trust() Trust
	Apply(ctx context.Context, files *Files) error
}

// StepResult is what one step did.
type StepResult struct {
	Name    string              `json:"name"`
	Trust   Trust               `json:"trust"`
	Changes []configtree.Change `json:"changes"`
	// Problems name files whose changes could not be diffed, such as a file
	// that uses YAML anchors. The step itself still applied.
	Problems []string `json:"problems,omitempty"`
}

// Result is the file set after the last step, and what each step did.
type Result struct {
	Files *Files
	Steps []StepResult
}

// Run applies steps in order to an empty file set.
func Run(ctx context.Context, steps []Step) (*Result, error) {
	if len(steps) == 0 {
		return nil, errors.New("configpipe: no steps")
	}
	seen := map[string]bool{}
	files := NewFiles()
	res := &Result{Files: files}
	for _, step := range steps {
		if step == nil {
			return nil, errors.New("configpipe: nil step")
		}
		if seen[step.Name()] {
			return nil, fmt.Errorf("configpipe: step %q appears twice", step.Name())
		}
		seen[step.Name()] = true
		before := files.clone()
		if err := step.Apply(ctx, files); err != nil {
			return nil, fmt.Errorf("step %s: %w", step.Name(), err)
		}
		changes, problems := diffFiles(before, files)
		res.Steps = append(res.Steps, StepResult{
			Name: step.Name(), Trust: step.Trust(), Changes: changes, Problems: problems,
		})
	}
	return res, nil
}

// Step returns the result of the named step.
func (r *Result) Step(name string) (StepResult, bool) {
	for _, s := range r.Steps {
		if s.Name == name {
			return s, true
		}
	}
	return StepResult{}, false
}

// StepNames returns the names of the steps in order.
func (r *Result) StepNames() []string {
	names := make([]string, len(r.Steps))
	for i, s := range r.Steps {
		names[i] = s.Name
	}
	return names
}

// A Write is one step's change at a blamed path.
type Write struct {
	Step   string            `json:"step"`
	Change configtree.Change `json:"change"`
}

// Blame returns every change, in step order, at or below path. The path is
// "<file>:<path>" or a bare path that matches in any file, written with list
// indexes or with identity keys, as [configtree.Change] shows them.
func (r *Result) Blame(query string) []Write {
	file, path := splitQuery(query)
	var out []Write
	for _, s := range r.Steps {
		for _, c := range s.Changes {
			if file != "" && string(c.File) != file {
				continue
			}
			if under(c.Path, path) || under(c.Ref, path) {
				out = append(out, Write{Step: s.Name, Change: c})
			}
		}
	}
	return out
}

func splitQuery(query string) (file, path string) {
	if i := strings.Index(query, ":"); i > 0 && strings.HasSuffix(query[:i], ".yaml") {
		return query[:i], query[i+1:]
	}
	return "", query
}

func under(p, prefix string) bool {
	if prefix == "" || p == prefix {
		return true
	}
	return strings.HasPrefix(p, prefix+".")
}

func diffFiles(before, after *Files) (changes []configtree.Change, problems []string) {
	names := slices.Sorted(maps.Keys(union(before, after)))
	for _, name := range names {
		old, _ := before.Get(name)
		now, present := after.Get(name)
		if bytes.Equal(old, now) {
			continue
		}
		file := after.allowlistFile(name)
		if !present {
			file = before.allowlistFile(name)
		}
		cs, err := diffFile(file, name, old, now)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		changes = append(changes, cs...)
	}
	return changes, problems
}

func union(a, b *Files) map[string]bool {
	out := map[string]bool{}
	for _, n := range a.Names() {
		out[n] = true
	}
	for _, n := range b.Names() {
		out[n] = true
	}
	return out
}
