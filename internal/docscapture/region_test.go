package docscapture

import (
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/pkg/doccapture"
)

// TestRegionAnchors pins the region table's CONTRACT rather than its contents:
// every entry resolves, names itself, and — the load-bearing part — any entry
// that falls back to a class name explains why.
//
// The class fallbacks are the debt in this table. An ARIA anchor breaks loudly
// when the accessibility contract breaks, which is a bug either way; a class
// anchor can be renamed by someone with no idea a manual depends on it, and the
// symptom is a region that matches nothing. Requiring a stated reason at each
// one keeps the count visible and the justification reviewable.
func TestRegionAnchors(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range regions {
		t.Run(r.Name, func(t *testing.T) {
			if r.Name == "" {
				t.Fatal("region has no name")
			}
			if seen[r.Name] {
				t.Fatalf("duplicate region name %q — the later entry would shadow the earlier", r.Name)
			}
			seen[r.Name] = true

			if r.Selector == "" {
				t.Fatalf("region %q has no selector", r.Name)
			}
			if r.Why == "" {
				t.Fatalf("region %q has no Why — every anchor states why it is the right one", r.Name)
			}

			// A class-based selector must say so. Detected structurally rather
			// than by a hand-maintained list, so a NEW class fallback added
			// later cannot slip in undocumented.
			if strings.Contains(r.Selector, ".") && !strings.Contains(r.Why, "CLASS FALLBACK") {
				t.Errorf("region %q anchors on a class (%q) but its Why does not say "+
					"CLASS FALLBACK. A class anchor is debt: state why no honest role exists",
					r.Name, r.Selector)
			}

			if _, err := selectorFor(r.Name); err != nil {
				t.Errorf("declared region %q does not resolve: %v", r.Name, err)
			}
		})
	}
}

// TestRegionsMatchVocabulary pins the selector table to
// [doccapture.RegionNames] in both directions. A name rela-docs accepts but
// this table lacks fails at capture time; a selector no name reaches is dead.
func TestRegionsMatchVocabulary(t *testing.T) {
	for _, name := range doccapture.RegionNames() {
		if _, err := selectorFor(name); err != nil {
			t.Errorf("vocabulary region %q: %v", name, err)
		}
	}
	for _, r := range regions {
		if !slices.Contains(doccapture.RegionNames(), r.Name) {
			t.Errorf("region %q is not in doccapture.RegionNames", r.Name)
		}
	}
}
