package metamodel

import (
	"strings"
	"testing"
)

const perBaseYAML = `
version: "1.0"
entities:
  policy:
    label: Policy
    id_prefix: "POL-"
    id_type: sequential
    faces:
      draft: {}
      published: {}
    properties:
      title: {type: string}
`

// TestValidationPer_Load pins the `per:` key (BUG-8KDJRFP): face and entity
// load, anything else is refused, and `per: entity` refuses `faces:` and
// `enforce:`.
func TestValidationPer_Load(t *testing.T) {
	tests := []struct {
		name string
		rule string
		want string
	}{
		{name: "per face", rule: `
    per: face
    then: ["title!="]`},
		{name: "per entity", rule: `
    per: entity
    then: ["title!="]`},
		{name: "per face with faces", rule: `
    per: face
    faces: [draft]
    then: ["title!="]`},
		{name: "unknown value", rule: `
    per: row
    then: ["title!="]`, want: "`per: row` is not supported"},
		{name: "per entity with faces", rule: `
    per: entity
    faces: [draft]
    then: ["title!="]`, want: "`per: entity` cannot be combined with `faces:`"},
		{name: "per entity with enforce", rule: `
    per: entity
    enforce: write
    then: ["title!="]`, want: "`per: entity` cannot be combined with `enforce:`"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			yaml := perBaseYAML + `
validations:
  - name: r
    entity_type: policy` + tc.rule + "\n"
			m, err := Parse([]byte(yaml))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Parse: %v", err)
				}
				if got := m.Validations[0].IsPerEntity(); got != strings.Contains(tc.rule, "per: entity") {
					t.Fatalf("IsPerEntity = %v", got)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Parse error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}
