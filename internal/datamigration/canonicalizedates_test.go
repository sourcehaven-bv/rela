package datamigration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// canonicalize_dates rewrites readable dates to their UTC day, notes the
// rest without changing them, and changes nothing on a second run.
func TestCanonicalizeDates(t *testing.T) {
	st := seedStore(t)
	ctx := context.Background()
	for id, due := range map[string]any{
		"TSK-4": "2026-12-04T23:00:00-05:00",
		"TSK-5": "TBD",
		"TSK-6": time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
	} {
		e := entity.New(id, "task")
		e.Properties = map[string]any{"title": id, "due": due}
		if err := st.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	f := mustParse(t, testName("dates"), mustFileYAML(t, metaV2(), metaV2(), "  - canonicalize_dates: {}\n"))
	r := newTestRunner(t, Deps{Store: st})
	res, err := r.Run(t.Context(), []*File{f}, true)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	step := res.Files[0].Steps[0]
	if step.Affected != 2 {
		t.Errorf("affected %d, want 2 (TSK-4 and TSK-6)", step.Affected)
	}
	for id, want := range map[string]any{
		"TSK-1": "01/02/2026", "TSK-3": "2026-03-04", "TSK-4": "2026-12-05", "TSK-5": "TBD", "TSK-6": "2026-12-04",
	} {
		if got := getEntity(t, st, id).Properties["due"]; got != want {
			t.Errorf("%s due = %v, want %v", id, got, want)
		}
	}
	notes := strings.Join(step.Notes, "\n")
	for _, id := range []string{"TSK-1", "TSK-5"} {
		if !strings.Contains(notes, id+":") {
			t.Errorf("notes %q do not name %s", notes, id)
		}
	}

	again := mustParse(t, testName("dates-again"), mustFileYAML(t, metaV2(), metaV2(), "  - canonicalize_dates: {entity: task}\n"))
	res, err = newTestRunner(t, Deps{Store: st}).Run(t.Context(), []*File{again}, true)
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if got := res.Files[0].Steps[0].Affected; got != 0 {
		t.Errorf("second run affected %d, want 0", got)
	}
}

func TestCanonicalizeDates_Validate(t *testing.T) {
	for _, tc := range []struct{ steps, want string }{
		{"  - canonicalize_dates: {entity: nope}\n", "not in the to-schema"},
		{"  - canonicalize_dates: {entity: person}\n", "no date property"},
		{"  - canonicalize_dates: {entity: task, property: due}\n", "property"},
	} {
		_, err := ParseFile(testName("bad"), mustFileYAML(t, metaV2(), metaV2(), tc.steps))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: err = %v, want %q", tc.steps, err, tc.want)
		}
	}
}
