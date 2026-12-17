package configtree

import (
	"strings"
	"testing"
)

// TestAllowlist_UISections pins design decision 4: only
// ui.deck.quick_entry is editable, and no UI block can be removed.
func TestAllowlist_UISections(t *testing.T) {
	cases := []struct {
		name, before, after string
		refused             string
	}{
		{"edit quick entry form", `{"ui":{"deck":{"quick_entry":{"form":"a"}}}}`,
			`{"ui":{"deck":{"quick_entry":{"form":"b"}}}}`, ""},
		{"add quick entry", `{}`, `{"ui":{"deck":{"quick_entry":{"form":"b","list":"l"}}}}`, ""},
		{"remove quick entry", `{"ui":{"deck":{"quick_entry":{"form":"a"},"about":{"version":"1"}}}}`,
			`{"ui":{"deck":{"about":{"version":"1"}}}}`, ""},
		{"clear quick entry list", `{"ui":{"deck":{"quick_entry":{"form":"a","list":"l"}}}}`,
			`{"ui":{"deck":{"quick_entry":{"form":"a"}}}}`, ""},
		{"edit about version", `{"ui":{"deck":{"about":{"version":"1"}}}}`,
			`{"ui":{"deck":{"about":{"version":"2"}}}}`, "ui.deck.about.version"},
		{"add another UI's key", `{}`, `{"ui":{"x":{"y":1}}}`, "ui.x.y"},
		{"edit another UI's key", `{"ui":{"x":{"y":1}}}`, `{"ui":{"x":{"y":2}}}`, "ui.x.y"},
		{"remove ui", `{"ui":{"deck":{"quick_entry":{"form":"a"}}}}`, `{}`, "ui"},
		{"remove ui.deck", `{"ui":{"deck":{"quick_entry":{"form":"a"}},"x":{"y":1}}}`,
			`{"ui":{"x":{"y":1}}}`, "ui.deck"},
		{"remove another UI", `{"ui":{"deck":{"quick_entry":{"form":"a"}},"sail":{"y":1}}}`,
			`{"ui":{"deck":{"quick_entry":{"form":"a"}}}}`, "ui.sail"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckEdit(DataEntryFile, treeOf(t, tc.before), treeOf(t, tc.after))
			if tc.refused == "" {
				if len(got) != 0 {
					t.Fatalf("refused %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Path != tc.refused {
				t.Fatalf("got %+v, want one refusal of %s", got, tc.refused)
			}
		})
	}
}

func TestLayoutFields(t *testing.T) {
	if layoutFields("") != nil {
		t.Fatal("unregistered UI")
	}
	fields := layoutFields("planner")
	for path, want := range map[string]bool{
		"ui.planner.screens.work.layout.[].span.slim": true,
		"ui.planner.groups.tasks.[].select":           true,
		"ui.planner.screens.work.layout.[].script":    false,
		"ui.planner.screens.work.actions":             false,
		"ui.other.groups.tasks.[].id":                 false,
	} {
		if anyMatch(fields, strings.Split(path, "."), match) != want {
			t.Error(path)
		}
	}
}

func TestLayoutEditsRequireMatchingUI(t *testing.T) {
	before := treeOf(t, `{"ui":{"planner":{"screens":{"work":{"layout":[{"id":"a","label":"A"}]}}}}}`)
	after := treeOf(t, `{"ui":{"planner":{"screens":{"work":{"layout":[{"id":"a","label":"B"}]}}}}}`)
	for _, name := range []string{"", "other", "planner"} {
		got := CheckEditWithLayout(DataEntryFile, before, after, name)
		if (len(got) == 0) != (name == "planner") {
			t.Errorf("UI %q, refusals %v", name, got)
		}
	}
}
