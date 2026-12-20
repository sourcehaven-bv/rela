package dataentryconfig

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

func loadMultiTypeMeta(t *testing.T) *metamodel.Metamodel {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"schema.yaml": `
version: "1.0"
includes: [isms.yaml, ops.yaml]
entities:
  ticket:
    label: Ticket
    id_prefix: "TKT-"
    query_scopes:
      open: "entity.status ~= 'done'"
    properties:
      title: { type: string, required: true }
      status: { type: enum, values: [new, doing, done] }
      priority: { type: enum, values: [low, high] }
      due: { type: date }
  bug:
    label: Bug
    id_prefix: "BUG-"
    properties:
      title: { type: string, required: true }
      status: { type: enum, values: [new, doing, done] }
      priority: { type: enum, values: [high, low] }
  task:
    abstract: true
    label: Task
    properties:
      title: { type: string, required: true }
relations:
  blocks: { from: [ticket, bug], to: [ticket, bug] }
`,
		"isms.yaml": `
namespace: isms
entities:
  task: { extends: task, label: ISMS task, id_prefix: "ISMS-" }
`,
		"ops.yaml": `
namespace: ops
entities:
  check: { extends: task, label: Ops check, id_prefix: "CHK-" }
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	meta, _, err := metamodel.Load(filepath.Join(dir, "schema.yaml"), storage.NewOsFS())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return meta
}

func validateMultiType(t *testing.T, data string) (*Config, error) {
	t.Helper()
	meta := loadMultiTypeMeta(t)
	full := []byte("version: \"1.0\"\nforms:\n" +
		"  new_ticket: { entity_type: ticket, fields: [{property: title}] }\n" +
		"  new_bug: { entity_type: bug, fields: [{property: title}] }\n" + data)
	var cfg Config
	if err := yaml.Unmarshal(full, &cfg); err != nil {
		t.Fatal(err)
	}
	return &cfg, ValidateConfig(full, &cfg, meta)
}

func TestValidateConfig_MultiTypeListAccepted(t *testing.T) {
	cfg, err := validateMultiType(t, `
lists:
  inbox:
    title: Inbox
    entity_types: [ticket, bug]
    columns: [{property: title}, {property: status}]
    sort: [{property: status, direction: asc}]
    filters: [{property: status, operator: "!=", value: done}]
    filter_controls: [{property: status}]
    condition: 'entity.status ~= "done"'
    create_forms: { ticket: new_ticket, bug: new_bug }
navigation:
  - { label: Inbox, list: inbox }
`)
	if err != nil {
		t.Fatalf("ValidateConfig: %v", err)
	}
	l := cfg.Lists["inbox"]
	if !l.IsMultiType() || !slices.Equal(l.RowTypes(), []string{"ticket", "bug"}) {
		t.Errorf("RowTypes = %v, multi = %v", l.RowTypes(), l.IsMultiType())
	}
	if !cfg.IsMultiTypeList("inbox") || cfg.IsMultiTypeList("missing") {
		t.Error("IsMultiTypeList")
	}
}

func TestValidateConfig_MultiTypeListAbstractExpansion(t *testing.T) {
	cfg, err := validateMultiType(t, `
lists:
  tasks: { title: Tasks, entity_types: [task], columns: [{property: title}] }
  mixed: { title: Mixed, entity_types: [isms.task, ticket], columns: [{property: title}] }
`)
	if err != nil {
		t.Fatalf("ValidateConfig: %v", err)
	}
	if got := cfg.Lists["tasks"].EntityTypes; !slices.Equal(got, []string{"isms.task", "ops.check"}) {
		t.Errorf("tasks entity_types = %v", got)
	}
	if got := cfg.Lists["mixed"].RowTypes(); !slices.Equal(got, []string{"isms.task", "ticket"}) {
		t.Errorf("mixed row types = %v", got)
	}
}

func TestValidateConfig_MultiTypeListOfOneTypeIsSingleType(t *testing.T) {
	cfg, err := validateMultiType(t, `
lists:
  one:
    title: One
    entity_types: [ticket]
    columns: [{property: title}]
    create_forms: { ticket: new_ticket }
`)
	if err != nil {
		t.Fatalf("ValidateConfig: %v", err)
	}
	l := cfg.Lists["one"]
	if l.IsMultiType() || l.EntityType != "ticket" || l.CreateForm != "new_ticket" || l.CreateForms != nil {
		t.Errorf("list = %+v, want a single-type ticket list with create_form new_ticket", l)
	}
}

func TestValidateConfig_MultiTypeListErrors(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"both keys", `
lists:
  l: { title: L, entity_type: ticket, entity_types: [ticket, bug], columns: [{property: title}] }
`, "sets both entity_type and entity_types"},
		{"duplicate", `
lists:
  l: { title: L, entity_types: [ticket, ticket, bug], columns: [{property: title}] }
`, `names "ticket" more than once`},
		{"duplicate through abstract", `
lists:
  l: { title: L, entity_types: [task, isms.task], columns: [{property: title}] }
`, `names "isms.task" more than once`},
		{"list id is a condition id", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}] }
  "l:bug": { title: B, entity_type: bug, columns: [{property: title}] }
`, `list id "l:bug" is also the condition id of list "l"`},
		{"create form for a type the list collapsed away", `
lists:
  l: { title: L, entity_types: [ticket], columns: [{property: title}], create_forms: { bug: new_bug } }
`, `create_forms names "bug", which is not among its entity_types`},
		{"unknown type", `
lists:
  l: { title: L, entity_types: [ticket, nope], columns: [{property: title}] }
`, `unknown entity type "nope"`},
		{"missing property", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: due}] }
`, `property "due" is not declared on bug`},
		{"enum order differs", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}], sort: [{property: priority}] }
`, `property "priority" differs`},
		{"relation column", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}, {relation: blocks}] }
`, "takes property and face columns only"},
		{"relation filter control", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}], filter_controls: [{relation: blocks}] }
`, "takes property filter controls only"},
		{"group_by refused", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}], group_by: {property: status} }
`, "group_by is not supported"},
		{"create_form refused", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}], create_form: new_ticket }
`, "create_form is not supported"},
		{"edit_form refused", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}], edit_form: new_ticket }
`, "edit_form is not supported"},
		{"create_forms wrong type", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}], create_forms: {bug: new_ticket} }
`, `form "new_ticket" creates "ticket"`},
		{"create_forms outside the types", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}], create_forms: {isms.task: new_ticket} }
`, "not one of its entity_types"},
		{"query_scope on one type only", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}], query_scope: open }
`, `query_scope "open" is not declared`},
		{"nav status refused", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}] }
navigation:
  - { label: L, list: l, status: [{tone: info, label: n}] }
`, `list "l" has several entity_types`},
		{"dashboard card refused", `
lists:
  l: { title: L, entity_types: [ticket, bug], columns: [{property: title}] }
dashboard:
  cards: [{title: C, list: l}]
`, `list "l" has several entity_types`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validateMultiType(t, tc.yaml)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("ValidateConfig: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestListConditionID_RoundTrip(t *testing.T) {
	id := ListConditionID("my:list", "isms.task")
	list, typ, ok := SplitListConditionID(id)
	if !ok || list != "my:list" || typ != "isms.task" {
		t.Errorf("split = %q, %q, %v", list, typ, ok)
	}
	if _, _, ok := SplitListConditionID("plain"); ok {
		t.Error("split of an id without a colon reported ok")
	}
}

func TestListSharesProperty_RefusesRollups(t *testing.T) {
	stored := metamodel.PropertyDef{Type: "integer"}
	rolled := metamodel.PropertyDef{Type: "integer", Rollup: &metamodel.RollupDef{}}
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{
		"a": {Properties: map[string]metamodel.PropertyDef{"n": stored, "r": rolled}},
		"b": {Properties: map[string]metamodel.PropertyDef{"n": stored, "r": rolled}},
		"c": {Properties: map[string]metamodel.PropertyDef{"n": rolled}},
	}}
	ab := List{ListTypes: ListTypes{EntityTypes: []string{"a", "b"}}}
	ac := List{ListTypes: ListTypes{EntityTypes: []string{"a", "c"}}}
	if !ab.SharesProperty(meta, "n") {
		t.Error("a stored property on both types is shared")
	}
	if ab.SharesProperty(meta, "r") {
		t.Error("a roll-up is not shared for sort or filter")
	}
	if ac.SharesProperty(meta, "n") {
		t.Error("stored on one type and rolled up on the other is not alike")
	}
}

// TestValidateConfig_MultiTypeQuery pins that a query's types are settled at
// load: an abstract type stands for its variants, in order.
func TestValidateConfig_MultiTypeQuery(t *testing.T) {
	cfg, err := validateMultiType(t, `
queries:
  checks: { entity_types: [task, bug], sort: [{property: title}] }
  blocked: { entity_types: [ticket, bug], facets: [status], anchors: [{relation: blocks, direction: incoming}] }
`)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Queries["checks"].EntityTypes; !slices.Equal(got, []string{"isms.task", "ops.check", "bug"}) {
		t.Errorf("entity_types = %v", got)
	}
	for query, want := range map[string]string{
		"{ entity_types: [task, isms.task] }":                                                    `names "isms.task" more than once`,
		"{ entity_type: task }":                                                                  `"task"`,
		"{ entity_types: [ticket, bug], sort: [{property: priority}] }":                          `property "priority" differs`,
		"{ entity_types: [ticket, bug], query_scope: open }":                                     `unknown query_scope "open" on "bug"`,
		"{ entity_types: [ticket, bug], anchors: [{relation: blocks}] }":                         "blocks",
		"{ entity_types: [ticket, bug], params: { p: { property: due } } }":                      `property "due" is not declared on bug`,
		"{ entity_types: [ticket, bug], params: { p: { query_scope: open } } }":                  `unknown query_scope "open" on "bug"`,
		"{ entity_types: [ticket, bug], filters: [{property: due, operator: \"=\", value: x}] }": `"due" is not declared on bug`,
	} {
		_, err := validateMultiType(t, "\nqueries:\n  q: "+query+"\n")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error = %v, want %q", query, err, want)
		}
	}
}
