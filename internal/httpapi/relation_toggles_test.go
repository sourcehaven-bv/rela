package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestRelationTogglesWire(t *testing.T) {
	meta, err := metamodel.Parse([]byte(`
version: "1"
entities:
  task: {label: Task, id_prefix: "TASK-", properties: {title: {type: string}}}
  person: {label: Person, id_prefix: "P-", properties: {name: {type: string}}}
relations:
  watched-by: {from: [task], to: [person]}
  responsible-for: {from: [person], to: [task], inverse: {id: assignee-of}}
`))
	if err != nil {
		t.Fatal(err)
	}
	got := relationTogglesWire(map[string]dataentryconfig.RelationToggle{
		"take":   {Relation: "assignee-of", Label: "Take", EntityTypes: []string{"task"}},
		"follow": {Relation: "watched-by", Label: "Follow", LabelActive: "Following", EntityTypes: []string{"task"}},
		"broken": {Relation: "nope", Label: "Broken"},
	}, meta)
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"name":"follow","relation":"watched-by","label":"Follow","label_active":"Following",` +
		`"entity_types":["task"],"stored_relation":"watched-by","entity_is_source":true},` +
		`{"name":"take","relation":"assignee-of","label":"Take","entity_types":["task"],` +
		`"stored_relation":"responsible-for","entity_is_source":false}]`
	if string(b) != want {
		t.Fatalf("wire =\n %s\nwant\n %s", b, want)
	}
	if b, _ := json.Marshal(relationTogglesWire(nil, meta)); string(b) != "[]" {
		t.Fatalf("no toggles = %s, want []", b)
	}
}

func TestConfig_ServesRelationToggles(t *testing.T) {
	app, _ := newPilesApp(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/_config", http.NoBody)
	rec := httptest.NewRecorder()
	app.schemaAPI.handleV1Config(rec, req)
	var conf map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &conf); err != nil {
		t.Fatal(err)
	}
	if string(conf["relation_toggles"]) != "[]" {
		t.Fatalf("_config relation_toggles = %s, want []", conf["relation_toggles"])
	}
}
