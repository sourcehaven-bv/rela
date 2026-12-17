package dataentryconfig

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Tests for `hide_empty_fields:` on view sections (TKT-NIJ7YF5).

func entryPropertiesSection(s *ViewSection) {
	s.Source = "entry"
	s.Display = "properties"
	s.Fields = []ViewSectionField{{Property: "title"}}
	s.HideEmptyFields = true
}

func TestSectionHideEmptyFields_AcceptsEntryProperties(t *testing.T) {
	cfg := sectionCreateConfig(nil)
	entryPropertiesSection(&cfg.Views["ticket_detail"].Sections[0])
	cfg.Views["ticket_detail"].Sections[0].Create = nil
	if got := validateOneView(t, cfg); got != "" {
		t.Fatalf("hide_empty_fields on an entry properties section must load, got: %s", got)
	}
}

func TestSectionHideEmptyFields_RefusedElsewhere(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*ViewSection)
	}{
		{name: "on a collection", mutate: func(s *ViewSection) { s.Source = "cats" }},
		{name: "on another display", mutate: func(s *ViewSection) { s.Display = "content" }},
		{name: "without a source", mutate: func(s *ViewSection) { s.Source = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := sectionCreateConfig(nil)
			sec := &cfg.Views["ticket_detail"].Sections[0]
			entryPropertiesSection(sec)
			tt.mutate(sec)
			got := validateOneView(t, cfg)
			if !strings.Contains(got, "sets hide_empty_fields, which only applies to a properties section with source: entry") {
				t.Errorf("want hide_empty_fields refused, got: %s", got)
			}
		})
	}
}

func TestSectionHideEmptyFields_RefusedInSidePanel(t *testing.T) {
	cfg := &Config{
		Forms: map[string]Form{
			"ticket_form": {
				EntityType: "ticket",
				Fields:     []FormField{{Property: "title"}},
				SidePanel: &SidePanelConfig{
					Sections: []ViewSection{
						{Heading: "Details", Source: "entry", Display: "properties", SectionPresentation: SectionPresentation{HideEmptyFields: true}},
					},
				},
			},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel())
	if err == nil || !strings.Contains(err.Error(), "side_panel section[0] sets hide_empty_fields") {
		t.Fatalf("want hide_empty_fields refused in a side panel, got: %v", err)
	}
}

func TestSectionHideEmptyFields_DecodesFromYAML(t *testing.T) {
	var sec ViewSection
	if err := yaml.Unmarshal([]byte("source: entry\ndisplay: properties\nhide_empty_fields: true\n"), &sec); err != nil {
		t.Fatal(err)
	}
	if !sec.HideEmptyFields {
		t.Error("hide_empty_fields: true did not decode")
	}
}
