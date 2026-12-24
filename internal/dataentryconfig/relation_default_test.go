package dataentryconfig

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateConfig_RelationDefault(t *testing.T) {
	meta := inverseTestMetamodel(t)
	from := func(rels ...FormRelation) Form { return Form{EntityType: "from_entity", Relations: rels} }
	tests := []struct {
		name string
		form Form
		want string
	}{
		{"signed-in user", from(FormRelation{Relation: "connects_to", Default: AssignUser}), ""},
		{"fixed id", from(FormRelation{Relation: "connects_to", Default: "TO-1"}), ""},
		{"in a step", Form{EntityType: "from_entity", Steps: []FormStep{
			{Title: "One", Relations: []FormRelation{{Relation: "connects_to", Default: AssignTarget}}}}},
			"only available on a page assign"},
		{"page target", from(FormRelation{Relation: "connects_to", Default: AssignTarget}),
			"only available on a page assign"},
		{"with a face", from(FormRelation{Relation: "connects_to", Default: "TO-1@draft"}), "names a face"},
		{"not an id", from(FormRelation{Relation: "connects_to", Default: "TO-1@"}), "is not an entity id"},
		{"twice", from(
			FormRelation{Relation: "connects_to", Default: AssignUser},
			FormRelation{Relation: "connects_to", Default: "TO-1"}), "set it on one field"},
		{"incoming by inference", Form{EntityType: "to_entity",
			Relations: []FormRelation{{Relation: "connects_to", Default: AssignUser}}}, "only an outgoing relation"},
		{"incoming by direction", Form{EntityType: "to_entity",
			Relations: []FormRelation{{Relation: "connects_to", Direction: DirectionIncoming, Default: "X-1"}}},
			"only an outgoing relation"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Forms: map[string]Form{"f": tc.form}}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error with %q", err, tc.want)
			}
		})
	}
}

func TestRelationDefault_WireHidesTheValue(t *testing.T) {
	got, err := json.Marshal([]FormRelation{{Relation: "r", Default: AssignUser}, {Relation: "s"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `[{"relation":"r","has_default":true},{"relation":"s"}]`; string(got) != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
