package httpapi

import (
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// TestView_HideEmptyFieldsPassthrough: `hide_empty_fields` reaches the wire as
// an `empty_fields` entry of the section's hide list, and a section without it
// carries no such entry. Every field still travels (TKT-NIJ7YF5).
func TestView_HideEmptyFieldsPassthrough(t *testing.T) {
	app, d := mentionedByApp(t, "ticket", "feature")
	fields := []ViewSectionField{{Property: "title"}, {Property: "status"}}
	app.Cfg().Views["fv"] = ViewConfig{Entry: ViewEntry{Type: "feature"}, Sections: []ViewSection{
		{Heading: "Details", Source: "entry", Display: "properties", Fields: fields, SectionPresentation: dataentryconfig.SectionPresentation{HideEmptyFields: true}},
		{Heading: "All", Source: "entry", Display: "properties", Fields: fields},
	}}
	got := featureView(t, app, d)
	if len(got.Sections) != 2 {
		t.Fatalf("sections = %d, want 2", len(got.Sections))
	}
	if hide := got.Sections[0].Hide; !slices.Equal(hide, []string{v1.SectionHideEmptyFields}) {
		t.Errorf("section hide = %v, want [empty_fields]", hide)
	}
	if n := len(got.Sections[0].Fields); n != len(fields) {
		t.Errorf("fields = %d, want every field (%d)", n, len(fields))
	}
	if hide := got.Sections[1].Hide; len(hide) != 0 {
		t.Errorf("section without the key: hide = %v, want none", hide)
	}
}
