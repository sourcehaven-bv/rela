package dataentryconfig

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestValidateSectionRelationFields(t *testing.T) {
	tests := []struct {
		name    string
		section ViewSection
		wantErr string
	}{
		{
			name: "valid",
			section: ViewSection{Source: "entry", Display: "properties", Fields: []ViewSectionField{
				{Property: "title"}, {Relation: "in-category", Label: "Category"},
			}},
		},
		{
			name: "property and relation",
			section: ViewSection{Source: "entry", Display: "properties", Fields: []ViewSectionField{
				{Property: "title", Relation: "in-category"},
			}},
			wantErr: "sets both property and relation",
		},
		{
			name: "cards section",
			section: ViewSection{Source: "entry", Display: "cards", Fields: []ViewSectionField{
				{Relation: "in-category"},
			}},
			wantErr: "only valid in a section with source: entry and display: properties",
		},
		{
			name: "unknown relation",
			section: ViewSection{Source: "entry", Display: "properties", Fields: []ViewSectionField{
				{Relation: "nope"},
			}},
			wantErr: `unknown relation "nope"`,
		},
		{
			name: "relation from another type",
			section: ViewSection{Source: "entry", Display: "properties", Fields: []ViewSectionField{
				{Relation: "offers-category"},
			}},
			wantErr: `does not start at entity type "ticket"`,
		},
		{
			name: "widget",
			section: ViewSection{Source: "entry", Display: "properties", Fields: []ViewSectionField{
				{Relation: "in-category", Widget: "textarea"},
			}},
			wantErr: "widget does not apply to a relation field",
		},
	}
	// style_from needs an enum property on the target; testMetamodel's ticket
	// has `status`, and offers-category's target is category (no enum).
	tests = append(tests,
		struct {
			name    string
			section ViewSection
			wantErr string
		}{
			name: "style_from on a non-enum property",
			section: ViewSection{Source: "entry", Display: "properties", Fields: []ViewSectionField{
				{Relation: "in-category", StyleFrom: "name"},
			}},
			wantErr: `style_from "name" on "category" is not an enum property`,
		},
		struct {
			name    string
			section ViewSection
			wantErr string
		}{
			name: "style_from unknown property",
			section: ViewSection{Source: "entry", Display: "properties", Fields: []ViewSectionField{
				{Relation: "in-category", StyleFrom: "color"},
			}},
			wantErr: `style_from "color" is not a property of "category"`,
		},
		struct {
			name    string
			section ViewSection
			wantErr string
		}{
			name: "style_from on a property field",
			section: ViewSection{Source: "entry", Display: "properties", Fields: []ViewSectionField{
				{Property: "title", StyleFrom: "status"},
			}},
			wantErr: "style_from applies only to a relation field",
		},
	)
	for _, d := range []struct {
		name    string
		field   ViewSectionField
		wantErr string
	}{
		{"incoming", ViewSectionField{Relation: "lists-ticket", Direction: DirectionIncoming}, ""},
		{"explicit outgoing", ViewSectionField{Relation: "in-category", Direction: DirectionOutgoing}, ""},
		{"incoming on a relation that starts at the entry",
			ViewSectionField{Relation: "in-category", Direction: DirectionIncoming},
			`relation "in-category" does not end at entity type "ticket"`},
		{"no direction on a relation that ends at the entry", ViewSectionField{Relation: "lists-ticket"},
			`relation "lists-ticket" does not start at entity type "ticket"`},
		{"incoming style_from is read on the source",
			ViewSectionField{Relation: "lists-ticket", Direction: DirectionIncoming, StyleFrom: "status"},
			`style_from "status" is not a property of "category"`},
		{"incoming style_from on an enum of the source",
			ViewSectionField{Relation: "lists-ticket", Direction: DirectionIncoming, StyleFrom: "tone"}, ""},
		{"direction on a property field", ViewSectionField{Property: "title", Direction: DirectionIncoming},
			"direction applies only to a relation field"},
		{"unknown direction", ViewSectionField{Relation: "in-category", Direction: "sideways"},
			`invalid direction "sideways"`},
	} {
		tests = append(tests, struct {
			name    string
			section ViewSection
			wantErr string
		}{d.name, ViewSection{Source: "entry", Display: "properties", Fields: []ViewSectionField{d.field}}, d.wantErr})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs := validateSectionRelationFields("v", 0, tt.section, "ticket", columnsFromMetamodel())
			got := strings.Join(errs, "\n")
			if tt.wantErr == "" {
				if got != "" {
					t.Fatalf("unexpected errors: %s", got)
				}
				return
			}
			if !strings.Contains(got, tt.wantErr) {
				t.Fatalf("errors = %q, want %q", got, tt.wantErr)
			}
		})
	}
}

// TestValidateSectionRelationFields_IncomingContentScope: an incoming field
// cannot show a content-scoped relation from a type with faces. Without faces,
// or outgoing, it can.
func TestValidateSectionRelationFields_IncomingContentScope(t *testing.T) {
	meta, err := metamodel.Parse([]byte(`
entities:
  policy: {label: Policy, id_prefix: POL, faces: {draft: {}, published: {}}, properties: {title: {type: string}}}
  note: {label: Note, id_prefix: NOTE, properties: {title: {type: string}}}
  task: {label: Task, id_prefix: TSK, properties: {title: {type: string}}}
relations:
  signs: {label: Signs, from: [note, policy], to: [task], scope: content}
  owns: {label: Owns, from: [policy], to: [task]}
  notes: {label: Notes, from: [note], to: [task], scope: content}
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		relation, entry string
		direction       Direction
		want            string
	}{
		{"signs", "task", DirectionIncoming,
			`relation "signs" has scope: content and starts at "policy", which has faces`},
		{"signs", "policy", DirectionOutgoing, ""},
		{"owns", "task", DirectionIncoming, ""},
		{"notes", "task", DirectionIncoming, ""},
	} {
		s := ViewSection{Source: "entry", Display: "properties", Fields: []ViewSectionField{
			{Relation: tc.relation, Direction: tc.direction},
		}}
		got := strings.Join(validateSectionRelationFields("v", 0, s, tc.entry, meta), "\n")
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s %s: errors = %q, want %q", tc.relation, tc.direction, got, tc.want)
		}
	}
}

// TestValidateConfig_ViewRelationField checks the rule is wired into
// validateViews and that a relation field passes the property checks.
func TestValidateConfig_ViewRelationField(t *testing.T) {
	cfg := &Config{Views: map[string]ViewConfig{"ticket": {
		Entry: ViewEntry{Type: "ticket"},
		Sections: []ViewSection{{Source: "entry", Display: "properties", Fields: []ViewSectionField{
			{Property: "title"}, {Relation: "in-category"},
		}}},
	}}}
	if errs := validateViews(cfg, columnsFromMetamodel()); len(errs) > 0 {
		t.Errorf("unexpected view errors: %v", errs)
	}
	cfg.Views["ticket"].Sections[0].Fields[1].Relation = "nope"
	if got := strings.Join(validateViews(cfg, columnsFromMetamodel()), "\n"); !strings.Contains(got, `unknown relation "nope"`) {
		t.Errorf("ValidateConfig did not report the unknown relation: %s", got)
	}
}

func TestValidateSectionRelationFields_StyleFromEnum(t *testing.T) {
	m := columnsFromMetamodel()
	cat := m.Entities["category"]
	cat.Properties["state"] = metamodel.PropertyDef{Type: "status"}
	m.Entities["category"] = cat
	s := ViewSection{Source: "entry", Display: "properties", Fields: []ViewSectionField{
		{Relation: "in-category", StyleFrom: "state"},
	}}
	if errs := validateSectionRelationFields("v", 0, s, "ticket", m); len(errs) > 0 {
		t.Errorf("unexpected errors: %v", errs)
	}
}
