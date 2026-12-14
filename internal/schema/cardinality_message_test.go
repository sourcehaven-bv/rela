package schema

import "testing"

func TestCardinalityViolationMessage(t *testing.T) {
	tests := []struct {
		name string
		v    CardinalityViolation
		want string
	}{
		{
			name: "outgoing minimum",
			v:    CardinalityViolation{RelationType: "contains", Constraint: "min_outgoing", Required: 1},
			want: "must have at least 1 'contains' relation(s), has 0",
		},
		{
			name: "incoming minimum through an inverse id names its relation",
			v: CardinalityViolation{RelationType: "contains", Inverse: "part-of", Constraint: "min_incoming",
				Required: 1},
			want: "must have at least 1 'part-of' (inverse of 'contains') relation(s), has 0",
		},
		{
			name: "incoming maximum through an inverse id",
			v: CardinalityViolation{RelationType: "contains", Inverse: "part-of", Constraint: "max_incoming",
				Required: 1, Actual: 2},
			want: "has more than 1 'part-of' (inverse of 'contains') relation(s): 2",
		},
		{
			name: "incoming maximum without an inverse id",
			v:    CardinalityViolation{RelationType: "contains", Constraint: "max_incoming", Required: 1, Actual: 2},
			want: "has more than 1 'contains' incoming relation(s): 2",
		},
		{
			name: "incoming minimum without an inverse id",
			v:    CardinalityViolation{RelationType: "contains", Constraint: "min_incoming", Required: 1},
			want: "must have at least 1 'contains' incoming relation(s), has 0",
		},
		{
			name: "outgoing maximum",
			v:    CardinalityViolation{RelationType: "contains", Constraint: "max_outgoing", Required: 1, Actual: 2},
			want: "has more than 1 'contains' relation(s): 2",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.v.Message(); got != tc.want {
				t.Errorf("Message() = %q, want %q", got, tc.want)
			}
		})
	}
}
