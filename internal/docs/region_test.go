package docs

import (
	"strings"
	"testing"
)

// TestRegionVocabularyIsClosed is the rule that makes the whole design work: a
// manual names a region, never a selector. An unknown name must be refused with
// the valid set, because a region that silently resolved to nothing would make
// every absent= claim pass for the wrong reason.
func TestRegionVocabularyIsClosed(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"typo", "kanban-cards"},
		{"a CSS selector", ".kanban-card"},
		{"an id selector", "#main-sidebar"},
		{"empty", ""},
		{"an XPath", "//div[@class='x']"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := lookupRegion(tc.input)
			if err == nil {
				t.Fatalf("lookupRegion(%q) succeeded; a non-vocabulary name must be refused", tc.input)
			}
			// The message must be actionable: it names the valid set.
			for _, want := range []string{"kanban-card", "menu", "badge"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error does not list region %q: %s", want, err)
				}
			}
			if !strings.Contains(err.Error(), "never a CSS selector") {
				t.Errorf("error should say a region is not a selector: %s", err)
			}
		})
	}
}

// TestRegionsCoverVocabulary pins the names the design doc committed to, so
// removing one is a deliberate act rather than a rename nobody noticed.
func TestRegionsCoverVocabulary(t *testing.T) {
	want := []string{
		"menu", "main", "list", "table-row", "kanban", "kanban-column",
		"kanban-card", "detail", "detail-section", "search-results",
		"analyze", "dashboard", "banner", "badge",
	}
	for _, name := range want {
		if _, err := lookupRegion(name); err != nil {
			t.Errorf("vocabulary region %q is missing: %v", name, err)
		}
	}
}
