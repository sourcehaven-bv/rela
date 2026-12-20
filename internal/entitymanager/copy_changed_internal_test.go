package entitymanager

import (
	"slices"
	"testing"
)

// TestChangedProperties_SkipsUnauthoredNames: a value nobody writes, such as
// a computed one, is neither set nor unset by a copy's field check.
func TestChangedProperties_SkipsUnauthoredNames(t *testing.T) {
	t.Parallel()
	before := map[string]any{"title": "a", "count": 1, "gone": "x", "derived_gone": 2}
	after := map[string]any{"title": "b", "count": 2, "new": "y"}
	skip := func(name string) bool { return name == "count" || name == "derived_gone" }
	set, unset := changedProperties(before, after, skip)
	if len(set) != 2 || set["title"] != "b" || set["new"] != "y" {
		t.Errorf("set = %v, want title and new", set)
	}
	if !slices.Equal(unset, []string{"gone"}) {
		t.Errorf("unset = %v, want [gone]", unset)
	}
}
