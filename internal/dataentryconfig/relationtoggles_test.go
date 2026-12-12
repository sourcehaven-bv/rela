package dataentryconfig

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// toggleMeta is testMetamodel with a person type, a watch relation stored
// ticket -> person and an assignment stored person -> ticket.
func toggleMeta() *metamodel.Metamodel {
	m := testMetamodel()
	m.Entities["person"] = metamodel.EntityDef{Label: "Person", IDPrefix: "P-"}
	m.Relations["watched-by"] = metamodel.RelationDef{From: []string{"ticket"}, To: []string{"person"}}
	m.Relations["responsible-for"] = metamodel.RelationDef{
		From: []string{"person"}, To: []string{"ticket"}, Inverse: &metamodel.InverseDef{ID: "assignee-of"},
	}
	return m
}

func TestValidateConfig_RelationToggles(t *testing.T) {
	cases := []struct {
		name, yaml, wantErr string
	}{
		{"stored relation", "relation_toggles: {follow: {relation: watched-by, label: Follow, label_active: Following, " +
			"icon: bell, icon_active: bell-active, entity_types: [ticket]}}", ""},
		{"inverse name", "relation_toggles: {take: {relation: assignee-of, label: Take, entity_types: [ticket]}}", ""},
		{"no label", "relation_toggles: {follow: {relation: watched-by, entity_types: [ticket]}}",
			"relation_toggles.follow: label is required"},
		{"no relation", "relation_toggles: {follow: {label: Follow, entity_types: [ticket]}}",
			"relation_toggles.follow: relation is required"},
		{"unknown relation", "relation_toggles: {follow: {relation: nope, label: Follow, entity_types: [ticket]}}",
			`relation "nope" is neither a relation nor an inverse name`},
		{"no types", "relation_toggles: {follow: {relation: watched-by, label: Follow}}", "entity_types is required"},
		{"wrong end", "relation_toggles: {follow: {relation: watched-by, label: Follow, entity_types: [category]}}",
			`"category" cannot stand at the entity's end of "watched-by"`},
		{"wrong end of an inverse", "relation_toggles: {take: {relation: assignee-of, label: Take, " +
			"entity_types: [person]}}", `"person" cannot stand at the entity's end of "assignee-of"`},
		{"unknown type", "relation_toggles: {follow: {relation: watched-by, label: Follow, entity_types: [nope]}}",
			`unknown entity type "nope"`},
		{"unknown icon", "relation_toggles: {follow: {relation: watched-by, label: Follow, icon: eyes, " +
			"entity_types: [ticket]}}", `relation_toggles.follow.icon: unknown icon "eyes"`},
		{"unknown key", "relation_toggles: {follow: {relation: watched-by, label: Follow, user_end: target, " +
			"entity_types: [ticket]}}", `relation_toggles.follow: unknown key "user_end"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte("version: \"1.0\"\n" + tc.yaml)
			var cfg Config
			if err := yaml.Unmarshal(data, &cfg); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			err := ValidateConfig(data, &cfg, toggleMeta())
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestRelationToggle_Ends(t *testing.T) {
	meta := toggleMeta()
	for _, tc := range []struct {
		relation string
		want     RelationToggleEnds
		ok       bool
	}{
		{"watched-by", RelationToggleEnds{Relation: "watched-by", EntityIsSource: true}, true},
		{"assignee-of", RelationToggleEnds{Relation: "responsible-for"}, true},
		{"nope", RelationToggleEnds{}, false},
	} {
		got, ok := RelationToggle{Relation: tc.relation}.Ends(meta)
		if got != tc.want || ok != tc.ok {
			t.Errorf("Ends(%s) = %+v, %v; want %+v, %v", tc.relation, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := (RelationToggle{Relation: "watched-by"}).Ends(nil); ok {
		t.Error("Ends without a schema resolved")
	}
}
