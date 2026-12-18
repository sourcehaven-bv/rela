package httpapi

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
)

// TestNavEntryFlyout pins that `open: flyout` reaches the sidebar payload as
// the list to open, and that the entry keeps its href: a modified click and
// the panel's expand control still need the full page.
func TestNavEntryFlyout(t *testing.T) {
	tests := []struct {
		name     string
		entry    dataentryconfig.NavigationEntry
		wantList string
	}{
		{"page by default", dataentryconfig.NavigationEntry{Label: "All", List: "all"}, ""},
		{"explicit page", dataentryconfig.NavigationEntry{Label: "All", List: "all", NavPlacement: dataentryconfig.NavPlacement{Open: "page"}}, ""},
		{"flyout", dataentryconfig.NavigationEntry{Label: "Mine", List: "mine", NavPlacement: dataentryconfig.NavPlacement{Open: "flyout"}}, "mine"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := navEntryToSidebarItem(tc.entry, nil)
			if got.Href != "/list/"+tc.entry.List {
				t.Errorf("Href = %q, want /list/%s", got.Href, tc.entry.List)
			}
			switch {
			case tc.wantList == "" && got.Flyout != nil:
				t.Errorf("Flyout = %+v, want nil", got.Flyout)
			case tc.wantList != "" && (got.Flyout == nil || got.Flyout.List != tc.wantList):
				t.Errorf("Flyout = %+v, want list %q", got.Flyout, tc.wantList)
			}
		})
	}
}

// TestNavEntryWeight pins that `weight: main` reaches the sidebar payload,
// except on a flyout entry, which a client never keeps in reach.
func TestNavEntryWeight(t *testing.T) {
	if got := navEntryToSidebarItem(dataentryconfig.NavigationEntry{Label: "All", List: "all", NavPlacement: dataentryconfig.NavPlacement{Weight: "main"}}, nil); got.Weight != "main" {
		t.Errorf("main entry Weight = %q", got.Weight)
	}
	if got := navEntryToSidebarItem(dataentryconfig.NavigationEntry{Label: "All", List: "all"}, nil); got.Weight != "" {
		t.Errorf("ordinary entry Weight = %q", got.Weight)
	}
	flyout := dataentryconfig.NavigationEntry{Label: "Mine", List: "mine", NavPlacement: dataentryconfig.NavPlacement{Open: "flyout", Weight: "main"}}
	if got := navEntryToSidebarItem(flyout, nil); got.Weight != "" {
		t.Errorf("flyout entry Weight = %q", got.Weight)
	}
}

func TestNamedDashboardFlyout(t *testing.T) {
	entry := dataentryconfig.NavigationEntry{Dashboard: "mine", NavPlacement: dataentryconfig.NavPlacement{Open: "flyout"}}
	got := navEntryToSidebarItem(entry, nil)
	if got.Href != "/dashboard/mine" || got.Flyout == nil || got.Flyout.Dashboard != "mine" || got.Flyout.List != "" {
		t.Fatalf("dashboard: %+v", got)
	}
}
