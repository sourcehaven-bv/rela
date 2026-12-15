package entitymanager

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/bodyhunk"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// TestJudgeValues_MaskReasons pins that a property the reviewer may not
// change is refused as such, not as unreadable.
func TestJudgeValues_MaskReasons(t *testing.T) {
	row := &foldedRow{
		chain: map[string][]any{"title": {"b"}, "secret": {"c"}, "fresh": {"d"}},
		patch: entity.Patch{Properties: map[string]any{"title": "b", "secret": "c", "fresh": "d"}},
	}
	stored := &entity.Entity{ID: "T-1", Type: "ticket", Properties: map[string]any{"title": "a"}}
	st, err := judgeValues(row, stored, map[string]string{"title": reasonUnwritable, "secret": reasonUnreadable},
		bodyhunk.NewBudget(MaxBodyEdits))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"title": reasonUnwritable, "secret": reasonUnreadable, "fresh": reasonChanged,
	} {
		if got := st.reason(name); got != want {
			t.Errorf("%s: reason %q, want %q", name, got, want)
		}
	}
	if st.props["title"] != CheckConflict || st.props["secret"] != CheckConflict {
		t.Errorf("masked properties are not conflicts: %v", st.props)
	}
}
