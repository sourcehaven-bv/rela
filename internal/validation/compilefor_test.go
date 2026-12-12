package validation

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestCompilesFor(t *testing.T) {
	t.Parallel()
	meta, err := metamodel.Parse([]byte(`
version: "1"
entities:
  report:
    label: Report
    id_prefix: REP
    faces: { draft: {}, published: {} }
    properties: { status: { type: string } }
  plain:
    label: Plain
    id_prefix: PL
    properties: { status: { type: string } }
  risk:
    label: Risk
    id_prefix: RISK
    properties: { title: { type: string } }
relations:
  covers: { from: [report, plain], to: [risk] }
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		rule    metamodel.ValidationRule
		typ     string
		face    string
		wantErr string
	}{
		{"filters parse", metamodel.ValidationRule{Name: "r", When: []string{"status=x"}, Then: []string{"status!="}},
			"report", "draft", ""},
		{"condition compiles", metamodel.ValidationRule{Name: "r", ThenCondition: "entity.status == 'ready'"},
			"report", "draft", ""},
		{"related on a faceless type", metamodel.ValidationRule{Name: "r", ThenCondition: "related(entity, 'covers')"},
			"plain", "", ""},
		{"related on a named face", metamodel.ValidationRule{Name: "r", ThenCondition: "related(entity, 'covers')"},
			"report", "draft", "cannot be answered on the named face"},
		{"relations on a faceless type", metamodel.ValidationRule{Name: "r", Relations: map[string]metamodel.RelationConstraint{
			"covers": {}}}, "plain", "", ""},
		{"relations on a named face", metamodel.ValidationRule{Name: "r", Relations: map[string]metamodel.RelationConstraint{
			"covers": {}}}, "report", "draft", "cannot be counted on the named face"},
		{"bad filter", metamodel.ValidationRule{Name: "r", Then: []string{"=="}}, "report", "draft", `validation "r"`},
		{"bad condition", metamodel.ValidationRule{Name: "r", WhenCondition: "entity.status =="},
			"report", "draft", "condition"},
		{"bad relation where", metamodel.ValidationRule{Name: "r", Relations: map[string]metamodel.RelationConstraint{
			"covers": {Where: []string{"=="}}}}, "report", "draft", `relations "covers"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := CompilesFor(meta, tc.rule, tc.typ, tc.face)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("want an error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}
