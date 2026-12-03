package pages

import (
	"maps"
	"net/url"
	"slices"

	halyard "github.com/vloothuis-lieuwes/halyard/go"

	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// Shell is the shell of the UI: the app name and one navigation entry per
// configured view, grouped by lens. A nil cfg gives an empty navigation.
func Shell(cfg *v1.Config) *halyard.Shell {
	s := &halyard.Shell{Halyard: halyard.Version, Title: "rela", Home: "/dashboard", Nav: []halyard.NavItem{}}
	if cfg == nil {
		return s
	}
	if cfg.App.Name != "" {
		s.Title = cfg.App.Name
	}
	s.Nav = append(s.Nav, halyard.NavItem{Label: "Dashboard", Path: "/dashboard"})
	s.Nav = append(s.Nav, navOf("Lists", "list", cfg.Lists)...)
	s.Nav = append(s.Nav, navOf("Boards", "kanban", cfg.Kanbans)...)
	s.Nav = append(s.Nav, navOf("Timelines", "gantt", cfg.Gantts)...)
	s.Nav = append(s.Nav, navOf("Calendars", "calendar", cfg.Calendars)...)
	s.Nav = append(s.Nav, navOf("Grids", "grid", cfg.Grids)...)
	s.Nav = append(s.Nav, navOf("Flows", "sankey", cfg.Sankeys)...)
	s.Nav = append(s.Nav, navOf("Dashboards", "dashboard", cfg.Dashboards)...)
	s.Nav = append(s.Nav, navOf("Documents", "document", cfg.Documents)...)
	s.Nav = append(s.Nav, navOf("Pages", "p", cfg.Pages)...)
	s.Nav = append(s.Nav, halyard.NavItem{Label: "Search", Path: "/search"})
	return s
}

func navOf[T any](group, prefix string, m map[string]T) []halyard.NavItem {
	out := make([]halyard.NavItem, 0, len(m))
	for _, id := range slices.Sorted(maps.Keys(m)) {
		title, _ := titled(m, id)
		out = append(out, halyard.NavItem{Label: title, Path: EntryPath(prefix, id), Group: group})
	}
	return out
}

// EntryPath is the Halyard path of config entry id under prefix.
func EntryPath(prefix, id string) string {
	return "/" + prefix + "/" + url.PathEscape(id)
}
