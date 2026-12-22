package mutsweep

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

// Statuses gremlins gives a mutant that [Compare] tells apart. Any other status
// is one without a verdict.
const (
	statusKilled     = "KILLED"
	statusLived      = "LIVED"
	statusNotCovered = "NOT COVERED"
	statusNotViable  = "NOT VIABLE"
)

// Outcome is what a sweep of one package says.
type Outcome string

// The outcomes. scripts/mutation-issues.sh reads these values.
const (
	Clean     Outcome = "clean"
	Findings  Outcome = "findings"
	NoVerdict Outcome = "no-verdict"
)

// Limits past which the sweep itself counts as broken. A full disk makes
// mutants fail to build, and a broken environment makes every test fail, which
// looks like a kill.
const (
	maxUndecidedPercent = 5  // new mutants without a verdict, of those tested
	maxNotViablePercent = 5  // mutants that do not compile, of all
	maxShrinkPercent    = 25 // baseline entries that are gone at once
	minShrink           = 10 // entries that may go whatever their share
)

// undecidedSuffix marks a baseline entry that had no verdict. It does not cover
// the same mutant once the tests are known to miss it.
const undecidedSuffix = " | no verdict"

// Mutant is one mutant that no test guards.
type Mutant struct {
	Key    string `json:"key"`
	ID     string `json:"id"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Source string `json:"source"`
	Status string `json:"status"`
}

// Report is the result of a sweep of one package.
type Report struct {
	Package   string         `json:"package"`
	Outcome   Outcome        `json:"outcome"`
	Reason    string         `json:"reason,omitempty"`
	Counts    map[string]int `json:"counts"`
	New       []Mutant       `json:"new"`
	Removable []string       `json:"removable"`
	unguarded []string
	shrunk    bool
}

// decided reports whether the sweep knows that the tests miss the mutant.
func (m Mutant) decided() bool { return m.Status == statusLived || m.Status == statusNotCovered }

// result is the part of the gremlins JSON output that a sweep reads.
type result struct {
	Files []struct {
		Mutations []mutation `json:"mutations"`
	} `json:"files"`
}

type mutation struct {
	ID       string `json:"id"`
	Function string `json:"function"`
	Type     string `json:"type"`
	Status   string `json:"status"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
}

// file returns the module-relative path, which is the first part of the id.
func (m mutation) file() string {
	file, _, _ := strings.Cut(m.ID, ":")
	return file
}

// Compare reads the gremlins output for pkg and reports the unguarded mutants
// that baseline does not hold. src is the module root that was mutated. An
// output that proves nothing gives [NoVerdict]; an error means that the output
// or a source file could not be read.
func Compare(pkg string, output []byte, baseline []string, src fs.FS) (Report, error) {
	var res result
	if err := json.Unmarshal(output, &res); err != nil {
		return Report{}, fmt.Errorf("read gremlins output for %s: %w", pkg, err)
	}
	var all []mutation
	for _, f := range res.Files {
		all = append(all, f.Mutations...)
	}
	mutants, err := identify(all, src)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Package: pkg, Counts: map[string]int{}, New: []Mutant{}, Removable: []string{}}
	accepted, unguarded := map[string]bool{}, map[string]bool{}
	for _, entry := range baseline {
		accepted[entry] = true
	}
	undecided := 0
	for _, m := range mutants {
		rep.Counts[m.Status]++
		if m.Status == statusKilled || m.Status == statusNotViable {
			continue
		}
		entry := m.Key
		if !m.decided() {
			entry += undecidedSuffix
		}
		rep.unguarded = append(rep.unguarded, entry)
		unguarded[m.Key] = true
		if accepted[m.Key] || accepted[entry] {
			continue
		}
		rep.New = append(rep.New, m)
		if !m.decided() {
			undecided++
		}
	}
	for _, entry := range baseline {
		if !unguarded[strings.TrimSuffix(entry, undecidedSuffix)] {
			rep.Removable = append(rep.Removable, entry)
		}
	}
	gone := len(rep.Removable)
	rep.shrunk = gone > minShrink && gone*100 > len(baseline)*maxShrinkPercent
	rep.judge(undecided, len(mutants))
	return rep, nil
}

// judge sets the outcome. undecided is how many new mutants have no verdict, and
// total how many mutants there are.
func (r *Report) judge(undecided, total int) {
	tested := 0
	for status, n := range r.Counts {
		if status != statusNotCovered && status != statusNotViable {
			tested += n
		}
	}
	switch {
	case tested == 0:
		r.Outcome, r.Reason = NoVerdict, "no mutant was tested"
	case r.Counts[statusKilled] == 0:
		r.Outcome, r.Reason = NoVerdict, "the tests killed no mutant at all"
	case r.Counts[statusNotViable]*100 > total*maxNotViablePercent:
		r.Outcome = NoVerdict
		r.Reason = fmt.Sprintf("%d of %d mutants do not compile", r.Counts[statusNotViable], total)
	case undecided*100 > tested*maxUndecidedPercent:
		r.Outcome = NoVerdict
		r.Reason = fmt.Sprintf("%d of %d tested mutants are new and have no verdict", undecided, tested)
	case r.shrunk:
		r.Outcome = NoVerdict
		r.Reason = fmt.Sprintf("%d baseline entries are gone at once; if that is right, "+
			"accept it with -update -allow-shrink", len(r.Removable))
	case len(r.New) > 0:
		r.Outcome = Findings
	default:
		r.Outcome = Clean
	}
}

// identify gives every mutation its key. Mutations with the same file,
// function, operator and line text are numbered in source order.
func identify(all []mutation, src fs.FS) ([]Mutant, error) {
	slices.SortFunc(all, func(a, b mutation) int {
		return cmp.Or(cmp.Compare(a.file(), b.file()), cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Column, b.Column), cmp.Compare(a.ID, b.ID))
	})
	lines := map[string][]string{}
	seen := map[string]int{}
	out := make([]Mutant, 0, len(all))
	for _, m := range all {
		file := m.file()
		if _, ok := lines[file]; !ok {
			text, err := fs.ReadFile(src, file)
			if err != nil {
				return nil, fmt.Errorf("read mutated source: %w", err)
			}
			lines[file] = strings.Split(string(text), "\n")
		}
		if m.Line < 1 || m.Line > len(lines[file]) {
			return nil, fmt.Errorf("mutant %s: line %d is outside the file", m.ID, m.Line)
		}
		source := strings.TrimSpace(lines[file][m.Line-1])
		base := strings.Join([]string{file, m.Function, m.Type, source}, " | ")
		seen[base]++
		out = append(out, Mutant{
			Key: fmt.Sprintf("%s | %d", base, seen[base]), ID: m.ID, File: file,
			Line: m.Line, Source: source, Status: m.Status,
		})
	}
	return out, nil
}

// Baseline maps a package to the keys of its accepted unguarded mutants.
type Baseline map[string][]string

// ParseBaseline reads a baseline file.
func ParseBaseline(data []byte) (Baseline, error) {
	b := Baseline{}
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("read mutation baseline: %w", err)
	}
	return b, nil
}

// Accept replaces the entries of the report's package with what the sweep
// found. It refuses a report without a verdict, which could empty the backlog.
// allowShrink accepts one that has no verdict only because many entries are gone.
func (b Baseline) Accept(r Report, allowShrink bool) error {
	if r.Outcome == NoVerdict && (!r.shrunk || !allowShrink) {
		return errors.New(r.Package + ": no verdict, so the baseline stays as it is: " + r.Reason)
	}
	keys := slices.Clone(r.unguarded)
	slices.Sort(keys)
	b[r.Package] = keys
	return nil
}
