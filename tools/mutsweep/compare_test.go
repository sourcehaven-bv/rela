package mutsweep

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const (
	testPkg  = "internal/acl"
	testFile = "internal/acl/a.go"
)

func mutant(line, column int, status string) mutation {
	return mutation{
		ID:       fmt.Sprintf("%s:F:INVERT_LOGICAL#%d%d", testFile, line, column),
		Function: "F", Type: "INVERT_LOGICAL", Status: status, Line: line, Column: column,
	}
}

func compare(t *testing.T, source string, baseline []string, muts ...mutation) Report {
	t.Helper()
	out, err := json.Marshal(map[string]any{"files": []any{map[string]any{"mutations": muts}}})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Compare(testPkg, out, baseline, fstest.MapFS{testFile: {Data: []byte(source)}})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func many(n int, status string) []mutation {
	out := make([]mutation, n)
	for i := range out {
		out[i] = mutant(1, i+1, status)
	}
	return out
}

func TestCompare_Outcome(t *testing.T) {
	killed := many(100, statusKilled)
	for _, tc := range []struct {
		name  string
		muts  []mutation
		want  Outcome
		fresh int
	}{
		{"all killed", killed, Clean, 0},
		{"one lived", append(slices.Clone(killed), mutant(2, 1, statusLived)), Findings, 1},
		{"one not covered", append(slices.Clone(killed), mutant(2, 1, statusNotCovered)), Findings, 1},
		{"one timed out", append(slices.Clone(killed), mutant(2, 1, "RUN TIMED OUT")), Findings, 1},
		{"one unknown status", append(slices.Clone(killed), mutant(2, 1, "SOMETHING NEW")), Findings, 1},
		{"not viable is no finding", append(slices.Clone(killed), mutant(2, 1, statusNotViable)), Clean, 0},
		{"too many timed out", append(many(90, statusKilled), many(10, "TIMED OUT")...), NoVerdict, 10},
		{"five percent timed out", append(many(95, statusKilled), many(5, "TIMED OUT")...), Findings, 5},
		{"just over five percent timed out", append(many(94, statusKilled), many(6, "TIMED OUT")...), NoVerdict, 6},
		{"builds fail", append(many(1, statusKilled), many(400, statusNotViable)...), NoVerdict, 0},
		{"no mutants", nil, NoVerdict, 0},
		{"nothing tested", many(3, statusNotCovered), NoVerdict, 3},
		{"nothing killed", many(3, statusLived), NoVerdict, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rep := compare(t, "a && b\nc && d\n", nil, tc.muts...)
			if rep.Outcome != tc.want || len(rep.New) != tc.fresh {
				t.Errorf("got %s with %d new, want %s with %d", rep.Outcome, len(rep.New), tc.want, tc.fresh)
			}
		})
	}
}

func TestCompare_BaselineFollowsTheCode(t *testing.T) {
	baseline := Baseline{}
	first := compare(t, "a && b\nc && d\n", nil, mutant(1, 3, statusKilled), mutant(2, 3, statusLived))
	if err := baseline.Accept(first, false); err != nil {
		t.Fatal(err)
	}
	accepted := baseline[testPkg]

	t.Run("lines moved", func(t *testing.T) {
		rep := compare(t, "\n\n\ta && b\n\tc && d\n", accepted, mutant(3, 3, statusKilled), mutant(4, 3, statusLived))
		if rep.Outcome != Clean || len(rep.Removable) != 0 {
			t.Errorf("got %+v", rep)
		}
	})
	t.Run("other code with the accepted id", func(t *testing.T) {
		rep := compare(t, "a && b\nx && y\n", accepted, mutant(1, 3, statusKilled), mutant(2, 3, statusLived))
		if rep.Outcome != Findings || !slices.Equal(rep.Removable, accepted) {
			t.Errorf("got %+v", rep)
		}
	})
	t.Run("now killed", func(t *testing.T) {
		rep := compare(t, "a && b\nc && d\n", accepted, mutant(1, 3, statusKilled), mutant(2, 3, statusKilled))
		if rep.Outcome != Clean || !slices.Equal(rep.Removable, accepted) {
			t.Errorf("got %+v", rep)
		}
	})
	t.Run("no longer covered", func(t *testing.T) {
		rep := compare(t, "a && b\nc && d\n", accepted, mutant(1, 3, statusKilled), mutant(2, 3, statusNotCovered))
		if rep.Outcome != Clean || len(rep.Removable) != 0 {
			t.Errorf("got %+v", rep)
		}
	})
	t.Run("a second equal line", func(t *testing.T) {
		rep := compare(t, "c && d\nc && d\n", accepted, mutant(1, 3, statusLived), mutant(2, 3, statusLived),
			mutant(1, 9, statusKilled))
		if len(rep.New) != 1 || rep.New[0].Line != 2 || !strings.HasSuffix(rep.New[0].Key, " | c && d | 3") {
			t.Errorf("got %+v", rep.New)
		}
	})
}

func TestCompare_BaselineGoneAtOnce(t *testing.T) {
	baseline := Baseline{}
	src := "a && b\nc && d\n"
	if err := baseline.Accept(compare(t, src, nil, append(many(40, statusLived), mutant(2, 1, statusKilled))...), false); err != nil {
		t.Fatal(err)
	}
	broken := compare(t, src, baseline[testPkg], append(many(40, statusKilled), mutant(2, 1, statusKilled))...)
	if broken.Outcome != NoVerdict {
		t.Fatalf("got %s, want %s", broken.Outcome, NoVerdict)
	}
	if err := baseline.Accept(broken, false); err == nil {
		t.Error("want an error without allowShrink")
	}
	if err := baseline.Accept(broken, true); err != nil || len(baseline[testPkg]) != 0 {
		t.Errorf("got %v with %d entries left", err, len(baseline[testPkg]))
	}
}

func TestCompare_UndecidedEntryDoesNotCoverALivedMutant(t *testing.T) {
	src := "a && b\nc && d\n"
	killed := many(100, statusKilled)
	baseline := Baseline{}
	if err := baseline.Accept(compare(t, src, nil, append(killed, mutant(2, 1, "TIMED OUT"))...), false); err != nil {
		t.Fatal(err)
	}
	for status, want := range map[string]Outcome{"TIMED OUT": Clean, "ERRORED": Clean, statusLived: Findings} {
		rep := compare(t, src, baseline[testPkg], append(killed, mutant(2, 1, status))...)
		if rep.Outcome != want || len(rep.Removable) != 0 {
			t.Errorf("%s: got %s with %v removable, want %s", status, rep.Outcome, rep.Removable, want)
		}
	}
}

func TestCompare_Errors(t *testing.T) {
	src := fstest.MapFS{testFile: {Data: []byte("a && b")}}
	for name, out := range map[string]string{
		"not json":     "boom",
		"missing file": `{"files":[{"mutations":[{"id":"internal/acl/b.go:F:X#1","line":1}]}]}`,
		"bad line":     `{"files":[{"mutations":[{"id":"internal/acl/a.go:F:X#1","line":9}]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Compare(testPkg, []byte(out), nil, src); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestAccept_RefusesWithoutVerdict(t *testing.T) {
	b := Baseline{testPkg: {"kept"}}
	if err := b.Accept(compare(t, "a && b", nil), true); err == nil {
		t.Error("want an error")
	}
	if !slices.Equal(b[testPkg], []string{"kept"}) {
		t.Errorf("baseline changed: %v", b)
	}
}

func TestMarkdown(t *testing.T) {
	muts := append(many(maxListed+300, statusKilled), mutant(2, 1, statusLived))
	rep := compare(t, "a && b\nx := `q` || y\n", nil, muts...)
	md := rep.Markdown()
	if want := "| `x := 'q' \\|\\| y` |"; !strings.Contains(md, want) {
		t.Errorf("want %q in:\n%s", want, md)
	}
	if got := codeCell("a\r@octocat\u2028`b`|"); got != "`a @octocat 'b'\\|`" {
		t.Errorf("codeCell gives %q", got)
	}
	if !strings.HasPrefix(md, "<!-- findings:") {
		t.Errorf("no hash on the first line:\n%s", md)
	}
	long := compare(t, strings.Repeat("x", 5000)+"\n", nil, append(many(1, statusKilled), many(maxListed+300, statusLived)...)...)
	if n := len(long.Markdown()); n > 60000 {
		t.Errorf("issue text has %d characters", n)
	}
}

func TestMarkdown_NamesWhereToReportPrivately(t *testing.T) {
	const doc, section = "docs/server-security.md", "Reporting vulnerabilities"
	md := compare(t, "a && b\n", nil, mutant(1, 1, statusLived)).Markdown()
	for _, want := range []string{doc, section} {
		if !strings.Contains(md, want) {
			t.Errorf("want %q in:\n%s", want, md)
		}
	}
	data, err := os.ReadFile("../../" + doc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "\n## "+section+"\n") {
		t.Errorf("%s has no section %q", doc, section)
	}
}

func TestWorkflowSweepsThePackages(t *testing.T) {
	data, err := os.ReadFile("../../.github/workflows/mutation-sweep.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"package: [" + strings.Join(Packages, ", ") + "]\n",
		"github.event_name == 'schedule'",
		`"$RUNNER_TEMP/reports" ` + strings.Join(Packages, " ") + "\n",
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the workflow lacks %q", want)
		}
	}
}

func TestBaselineFile(t *testing.T) {
	data, err := os.ReadFile("baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseBaseline(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range Packages {
		if _, ok := b[pkg]; !ok {
			t.Errorf("no baseline for %s: run `just mutation-sweep-update %s`", pkg, pkg)
		}
	}
	for pkg := range b {
		if !slices.Contains(Packages, pkg) {
			t.Errorf("baseline has %s, which no sweep covers", pkg)
		}
	}
}
