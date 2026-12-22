package entitymanager

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// TestUpdatedNames_EscapesSeparators: a property name may hold a comma, a
// semicolon or a backslash, which must not read as the next name or part.
func TestUpdatedNames_EscapesSeparators(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{nil, "updated"},
		{[]string{"some property", "é"}, "updated: some property,é"},
		{[]string{"a,b", "c; content"}, `updated: a\,b,c\; content`},
		{[]string{`a\`, `b\,c`}, `updated: a\\,b\\\,c`},
	} {
		if got := updatedNames(tc.names, summaryLimit); got != tc.want {
			t.Errorf("updatedNames(%q) = %q, want %q", tc.names, got, tc.want)
		}
	}
}

// TestSummaries_FitAStoredField: every summary that lists properties is
// stored whole, with the body mark and the hook, whatever the number and
// length of the names.
func TestSummaries_FitAStoredField(t *testing.T) {
	t.Parallel()
	props := func(prefix string, n int) map[string]any {
		out := map[string]any{}
		for i := range n {
			out[fmt.Sprintf("%s%04d", prefix, i)] = "x"
		}
		return out
	}
	names := func(m map[string]any) []string { return changedNames(nil, m) }
	hook := func(name string, changed ...string) hookApplied { return hookApplied{name: name, changed: changed} }
	old := &entity.Entity{Type: "requirement"}
	many, few := props("é,", 500), props("own", 2)
	hooked := props("hook", 500)
	both := func(a, b map[string]any) map[string]any {
		out := cloneProperties(a)
		maps.Copy(out, b)
		return out
	}
	update := func(own, byHook map[string]any, name string) string {
		e := &entity.Entity{Type: "requirement", Properties: both(own, byHook), Content: "new"}
		return updateSummary(old, e, own, hook(name, names(byHook)...))
	}
	long := "hooks/" + strings.Repeat("d", 2000) + ".lua"
	for _, tc := range []struct {
		name, got string
		parts     []string
	}{
		{"update", update(many, nil, ""), []string{`updated: é\,0000,`, ",…; content"}},
		{"hook, many own", update(many, props("hook", 2), "hooks/a.lua"),
			[]string{"…; content; hook:hooks/a.lua: hook0000,hook0001"}},
		{"hook, many of the hook", update(few, hooked, "hooks/a.lua"),
			[]string{"updated: own0000,own0001; content; hook:hooks/a.lua: hook0000,", ",…"}},
		{"hook, many of both", update(many, hooked, "hooks/a.lua"),
			[]string{`updated: é\,0000,`, "…; content; hook:hooks/a.lua: hook0000,", ",…"}},
		{"long hook name", update(many, hooked, long), []string{"…; content; hook:hooks/ddd", "….lua: hook0000,"}},
		{"relation", updateRelationSummary(nil, many), []string{`updated: é\,0000,`, ",…"}},
		{"one long name", updateRelationSummary(nil, map[string]any{strings.Repeat("n", 3000): 1, "a": 1}),
			[]string{"updated: a,…"}},
		{"create", createdByHook(hook("hooks/a.lua", names(hooked)...)),
			[]string{"created; hook:hooks/a.lua: hook0000,", ",…"}},
	} {
		if stored := audit.Prepare(audit.Record{Summary: tc.got}).Summary; stored != tc.got {
			t.Errorf("%s: the stored summary is cut", tc.name)
		}
		if n := len([]rune(tc.got)); n >= audit.FieldLimit {
			t.Errorf("%s: %d characters, want below %d", tc.name, n, audit.FieldLimit)
		}
		rest := tc.got
		for _, p := range tc.parts {
			_, after, ok := strings.Cut(rest, p)
			if !ok {
				t.Errorf("%s: summary %q misses %q", tc.name, tc.got, p)
			}
			rest = after
		}
	}
}
