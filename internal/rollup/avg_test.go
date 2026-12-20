package rollup_test

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/rollup"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// avgSchema averages a property of each numeric type over related
// entities (TKT-A2SOOZZ).
const avgSchema = `version: "1.0"
entities:
  project:
    label: Project
    id_prefix: "PRJ-"
    properties:
      avg_cents:
        type: decimal
        rollup: { via: has, avg: cents }
      avg_amount:
        type: decimal
        rollup: { via: has, avg: amount }
      avg_rounded:
        type: decimal
        scale: 1
        rollup: { via: has, avg: amount }
      avg_cents_rounded:
        type: decimal
        scale: 0
        rollup: { via: has, avg: cents }
      avg_loose:
        type: decimal
        scale: 3
        rollup: { via: has, avg: loose }
  ticket:
    label: Ticket
    id_prefix: "TKT-"
    properties:
      cents: {type: integer}
      amount: {type: decimal, scale: 3}
      loose: {type: decimal}
      title: {type: string}
relations:
  has:
    from: [project]
    to: [ticket]
`

func TestCompile_Avg(t *testing.T) {
	t.Parallel()
	meta, err := metamodel.Parse([]byte(avgSchema))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	set, err := rollup.Compile(meta)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	got := map[string]rollup.Column{}
	for _, c := range set.For("project") {
		got[c.Property] = c
	}
	tests := []struct {
		property string
		decimal  bool
		places   int
	}{
		{"avg_cents", false, 2},
		{"avg_amount", true, 5},
		{"avg_rounded", true, 1},
		{"avg_cents_rounded", false, 0},
		{"avg_loose", true, 3},
	}
	for _, tc := range tests {
		c := got[tc.property]
		if c.StoreFunc() != store.RollupAvg || c.Decimal != tc.decimal || c.Places() != tc.places ||
			len(c.Reads) != 1 || c.Reads[0] != c.Value {

			t.Errorf("%s compiled to %+v, want avg, decimal %v, places %d, reading its value",
				tc.property, c, tc.decimal, tc.places)
		}
	}
}

func TestCompile_AvgRejects(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		replace [2]string
		want    string
	}{
		{
			name:    "avg declared integer",
			replace: [2]string{"avg_cents:\n        type: decimal", "avg_cents:\n        type: integer"},
			want:    `avg needs type decimal, not "integer"`,
		},
		{
			name:    "avg of a string",
			replace: [2]string{"avg: cents", "avg: title"},
			want:    `avg "title" has type "string"; avg needs integer or decimal`,
		},
		{
			name:    "decimal without a scale",
			replace: [2]string{"amount: {type: decimal, scale: 3}", "amount: {type: decimal}"},
			want:    `avg "amount" needs a declared scale on "ticket", or on the roll-up`,
		},
		{
			name:    "along",
			replace: [2]string{"{ via: has, avg: cents }", "{ along: [has], max_depth: 2, avg: cents, condition: {ticket: \"true\"} }"},
			want:    `along folds exists, min or max, not avg`,
		},
		{
			name:    "via with condition",
			replace: [2]string{"{ via: has, avg: cents }", "{ via: has, avg: cents, condition: {ticket: \"true\"} }"},
			want:    `a via with condition folds exists, count, min or max, not avg`,
		},
		{
			name:    "siblings_before",
			replace: [2]string{"{ via: has, avg: cents }", "{ siblings_before: has, avg: cents }"},
			want:    `siblings_before folds exists or count, not avg`,
		},
		{
			name:    "unknown property",
			replace: [2]string{"avg: cents", "avg: nope"},
			want:    `avg "nope" is not a property of "ticket"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(avgSchema, tc.replace[0], tc.replace[1], 1)
			if src == avgSchema {
				t.Fatalf("replacement %q not found", tc.replace[0])
			}
			meta, err := metamodel.Parse([]byte(src))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			_, err = rollup.Compile(meta)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Compile error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}
