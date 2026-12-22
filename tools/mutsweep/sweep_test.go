package mutsweep

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// newSweep returns a sweep over fake packages a, b and c, each with the given
// gremlins statuses. A package without statuses fails to run.
func newSweep(t *testing.T, statuses map[string][]string) Sweep {
	t.Helper()
	root := t.TempDir()
	put := func(name, text string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), filePerm); err != nil {
			t.Fatal(err)
		}
	}
	put("a.go", "a && b\n")
	put("baseline.json", `{"a": ["old"], "b": ["kept"]}`)
	return Sweep{
		Root: root, BaselinePath: filepath.Join(root, "baseline.json"), Out: root, Log: &bytes.Buffer{},
		Mutate: func(_ context.Context, pkg, raw string) error {
			if len(statuses[pkg]) == 0 {
				return errors.New("boom")
			}
			var muts []mutation
			for i, status := range statuses[pkg] {
				muts = append(muts, mutation{ID: "a.go:F:X#1", Function: "F", Type: "X", Status: status, Line: 1, Column: i})
			}
			data, err := json.Marshal(map[string]any{"files": []any{map[string]any{"mutations": muts}}})
			if err != nil {
				return err
			}
			return os.WriteFile(raw, data, filePerm)
		},
	}
}

func TestSweep_ExitCode(t *testing.T) {
	s := newSweep(t, map[string][]string{"a": {statusKilled}, "c": {statusKilled, statusLived}})
	for _, tc := range []struct {
		name string
		pkgs []string
		want int
	}{
		{"clean", []string{"./a/"}, ExitClean},
		{"findings", []string{"c", "a"}, ExitFindings},
		{"failed run", []string{"b"}, ExitNoVerdict},
		{"failed run before findings", []string{"b", "c"}, ExitNoVerdict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.Run(t.Context(), tc.pkgs)
			if err != nil || got != tc.want {
				t.Errorf("got %d, %v; want %d", got, err, tc.want)
			}
		})
	}
	for pkg, want := range map[string]Outcome{"a": Clean, "b": NoVerdict, "c": Findings} {
		data, err := os.ReadFile(filepath.Join(s.Out, pkg+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var rep Report
		if err := json.Unmarshal(data, &rep); err != nil || rep.Outcome != want {
			t.Errorf("%s: report says %q, %v; want %q", pkg, rep.Outcome, err, want)
		}
	}
}

func TestSweep_UpdateKeepsWhatHasAVerdict(t *testing.T) {
	s := newSweep(t, map[string][]string{"a": {statusKilled}, "c": {statusKilled, statusLived}})
	s.Update = true
	code, err := s.Run(t.Context(), []string{"a", "b", "c"})
	if err != nil || code != ExitNoVerdict {
		t.Errorf("got %d, %v; want %d", code, err, ExitNoVerdict)
	}
	data, err := os.ReadFile(s.BaselinePath)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseBaseline(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(b["a"]) != 0 || len(b["b"]) != 1 || len(b["c"]) != 1 {
		t.Errorf("got %v", b)
	}
	if code, err := s.Run(t.Context(), []string{"c"}); err != nil || code != ExitClean {
		t.Errorf("after the update: got %d, %v", code, err)
	}
}
