package dataentryconfig

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// TestValidTopLevelKeysMatchConfigStruct guards the same drift class as
// BUG-5XIN07 (the metamodel loader's whitelist), applied to app.yaml:
// validTopLevelKeys is a hand-maintained duplicate of the Config struct's
// top-level yaml tags, so a newly-added field could be silently rejected by
// checkUnknownKeys. This asserts every top-level yaml tag on Config is
// whitelisted, so such a field fails this test before it can reach a user.
func TestValidTopLevelKeysMatchConfigStruct(t *testing.T) {
	for field := range reflect.TypeFor[Config]().Fields() {
		tag := field.Tag.Get("yaml")
		if tag == "" || tag == "-" {
			continue // computed / non-YAML field
		}
		key, _, _ := strings.Cut(tag, ",")
		if key == "" {
			continue
		}
		if !validTopLevelKeys[key] {
			t.Errorf("Config field %q (yaml:%q) is not in validTopLevelKeys — "+
				"checkUnknownKeys will reject a config that uses it", field.Name, key)
		}
	}
}

// testMetamodel returns a metamodel for testing
func testMetamodel() *metamodel.Metamodel {
	m := &metamodel.Metamodel{
		Version: "1.0",
		Types: map[string]metamodel.CustomType{
			"status": {
				Values:  []string{"open", "in-progress", "closed"},
				Default: "open",
			},
			"priority": {
				Values: []string{"high", "medium", "low"},
			},
		},
		Entities: map[string]metamodel.EntityDef{
			"ticket": {
				Label:    "Ticket",
				IDPrefix: "TKT-",
				Properties: map[string]metamodel.PropertyDef{
					"title":    {Type: "string", Required: true},
					"status":   {Type: "status"},
					"priority": {Type: "priority"},
					"assignee": {Type: "string"},
					"tags":     {Type: "string", List: true},
					// Integer matrix axes (TKT-BRAM1A): one declared range
					// that fits a matrix axis and one that does not.
					"impact": {Type: "integer", Min: new(1), Max: new(5)},
					"score":  {Type: "integer", Min: new(0), Max: new(100)},
				},
			},
			"category": {
				Label:    "Category",
				IDPrefix: "CAT-",
				Properties: map[string]metamodel.PropertyDef{
					"name":        {Type: "string", Required: true},
					"description": {Type: "string"},
				},
			},
		},
		Relations: map[string]metamodel.RelationDef{
			"belongs-to": {
				Label: "belongs to",
				From:  []string{"ticket"},
				To:    []string{"category"},
			},
			// A heterogeneous relation, so tests can cover the case a
			// third of rela's real relations are in: several `to:` types.
			"relates-to": {
				Label: "relates to",
				From:  []string{"ticket"},
				To:    []string{"ticket", "category"},
			},
			"blocks": {
				Label: "blocks",
				From:  []string{"ticket"},
				To:    []string{"ticket"},
			},
		},
	}
	return m
}

func TestValidateConfig_ValidConfig(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Version: "1.0",
		App:     AppConfig{Name: "Test App"},
		Forms: map[string]Form{
			"create_ticket": {
				EntityType: "ticket",
				Title:      "New Ticket",
				Fields: []FormField{
					{Property: "title"},
					{Property: "status"},
				},
				Relations: []FormRelation{
					{Relation: "belongs-to", Direction: "outgoing"},
				},
			},
		},
		Lists: map[string]List{
			"all_tickets": {
				EntityType: "ticket",
				Title:      "All Tickets",
				Columns: []ListColumn{
					{Property: "title"},
					{Property: "status"},
				},
				ListForms: ListForms{
					CreateForm: "create_ticket",
					DetailView: "ticket_view",
				},
			},
		},
		Views: map[string]ViewConfig{
			"ticket_view": {
				Title: "Ticket View",
				Entry: ViewEntry{Type: "ticket"},
				Traverse: []ViewTraverse{
					{From: "entry", Follow: "blocks", CollectAs: "blocked"},
				},
				Sections: []ViewSection{
					{Source: "entry", Display: "properties"},
					{Source: "blocked", Display: "table"},
				},
			},
		},
		Navigation: []NavigationEntry{
			{Label: "Tickets", List: "all_tickets"},
		},
	}

	data := []byte(`version: "1.0"`)

	err := ValidateConfig(data, cfg, meta)
	if err != nil {
		t.Errorf("expected valid config to pass, got error: %v", err)
	}
}

func TestValidateConfig_UnknownTopLevelKey(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{}

	data := []byte(`
version: "1.0"
form:
  test: {}
`)

	err := ValidateConfig(data, cfg, meta)
	if err == nil {
		t.Fatal("expected error for unknown key 'form'")
	}
	if !strings.Contains(err.Error(), `unknown key "form"`) {
		t.Errorf("expected error about unknown key, got: %v", err)
	}
	if !strings.Contains(err.Error(), `did you mean "forms"`) {
		t.Errorf("expected suggestion for 'forms', got: %v", err)
	}
}

func TestValidateConfig_Errors(t *testing.T) {
	tests := []struct {
		name string
		cfg  *Config
		want []string
	}{
		{
			name: "UnknownFormEntityType",
			cfg: &Config{
				Forms: map[string]Form{
					"test": {EntityType: "unknown_type"},
				},
			},
			want: []string{`form "test": unknown entity type "unknown_type"`},
		},
		{
			name: "UnknownFormFieldProperty",
			cfg: &Config{
				Forms: map[string]Form{
					"test": {
						EntityType: "ticket",
						Fields:     []FormField{{Property: "unknown_prop"}},
					},
				},
			},
			want: []string{`property "unknown_prop" not in metamodel`},
		},
		{
			name: "InvalidTransitions",
			cfg: &Config{
				Forms: map[string]Form{
					"test": {
						EntityType: "ticket",
						Fields: []FormField{{
							Property: "status",
							Transitions: map[string][]string{
								"invalid_state": {"open"},
								"open":          {"invalid_target"},
							},
						}},
					},
				},
			},
			want: []string{`invalid from-state "invalid_state"`, `invalid to-state "invalid_target"`},
		},
		{
			name: "UnknownFormRelation",
			cfg: &Config{
				Forms: map[string]Form{
					"test": {
						EntityType: "ticket",
						Relations:  []FormRelation{{Relation: "unknown_rel"}},
					},
				},
			},
			want: []string{`unknown relation "unknown_rel"`},
		},
		{
			name: "InvalidRelationDirection",
			cfg: &Config{
				Forms: map[string]Form{
					"test": {
						EntityType: "ticket",
						Relations:  []FormRelation{{Relation: "blocks", Direction: "both"}},
					},
				},
			},
			want: []string{`invalid direction "both"`},
		},
		{
			name: "InvalidRelationWidget",
			cfg: &Config{
				Forms: map[string]Form{
					"test": {
						EntityType: "ticket",
						Relations:  []FormRelation{{Relation: "blocks", Widget: "banana"}},
					},
				},
			},
			want: []string{`invalid widget "banana"`},
		},
		{
			name: "WizardStepsAndFlatMutuallyExclusive",
			cfg: &Config{
				Forms: map[string]Form{
					"mixed": {
						EntityType: "ticket",
						Fields:     []FormField{{Property: "title"}},
						Steps:      []FormStep{{Title: "Step 1", Fields: []FormField{{Property: "status"}}}},
					},
				},
			},
			want: []string{"either top-level fields/relations OR steps"},
		},
		{
			name: "WizardStepUnknownProperty",
			cfg: &Config{
				Forms: map[string]Form{
					"wizard": {
						EntityType: "ticket",
						Steps: []FormStep{
							{Title: "Step 1", Fields: []FormField{{Property: "unknown_prop"}}},
						},
					},
				},
			},
			want: []string{`step[0] field[0] property "unknown_prop" not in metamodel`},
		},
		{
			name: "WizardStepMissingTitle",
			cfg: &Config{
				Forms: map[string]Form{
					"wizard": {
						EntityType: "ticket",
						Steps:      []FormStep{{Fields: []FormField{{Property: "title"}}}},
					},
				},
			},
			want: []string{"step[0] has no title"},
		},
		{
			name: "UnknownListEntityType",
			cfg: &Config{
				Lists: map[string]List{
					"test": {EntityType: "unknown_type"},
				},
			},
			want: []string{`list "test": unknown entity type "unknown_type"`},
		},
		{
			name: "UnknownListColumnProperty",
			cfg: &Config{
				Lists: map[string]List{
					"test": {
						EntityType: "ticket",
						Columns:    []ListColumn{{Property: "unknown_prop"}},
					},
				},
			},
			want: []string{`column[0] property "unknown_prop" not in metamodel`},
		},
		{
			name: "UnknownListColumnRelation",
			cfg: &Config{
				Lists: map[string]List{
					"test": {
						EntityType: "ticket",
						Columns:    []ListColumn{{Relation: "unknown_rel"}},
					},
				},
			},
			want: []string{`column[0] references unknown relation "unknown_rel"`},
		},
		{
			name: "InvalidSortDirection",
			cfg: &Config{
				Lists: map[string]List{
					"test": {
						EntityType: "ticket",
						Sort:       []SortSpec{{Property: "title", Direction: "up"}},
					},
				},
			},
			want: []string{`invalid direction "up"`},
		},
		// `=~` is regex syntax from rela's OTHER filter languages (search,
		// calfeed where, CLI) and was wrongly accepted here for months while
		// no layer below could evaluate it (the SPA degraded it to `eq`).
		{
			name: "InvalidFilterOperator",
			cfg: &Config{
				Lists: map[string]List{
					"test": {
						EntityType: "ticket",
						Filters:    []FilterConfig{{Property: "status", Operator: "=~"}},
					},
				},
			},
			want: []string{`invalid operator "=~"`},
		},
		{
			name: "ListReferencesUnknownForm",
			cfg: &Config{
				Forms: map[string]Form{
					"create_ticket": {EntityType: "ticket"},
				},
				Lists: map[string]List{
					"test": {
						EntityType: "ticket",
						ListForms:  ListForms{CreateForm: "nonexistent_form"},
					},
				},
			},
			want: []string{`references unknown form "nonexistent_form"`},
		},
		{
			name: "ListReferencesUnknownView",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"ticket_view": {Entry: ViewEntry{Type: "ticket"}},
				},
				Lists: map[string]List{
					"test": {
						EntityType: "ticket",
						ListForms:  ListForms{DetailView: "nonexistent_view"},
					},
				},
			},
			want: []string{`references unknown view "nonexistent_view"`},
		},
		{
			name: "ViewUnknownEntryType",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"test": {Entry: ViewEntry{Type: "unknown_type"}},
				},
			},
			want: []string{`entry type "unknown_type" not in metamodel`},
		},
		{
			name: "ViewTraverseUnknownCollection",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"test": {
						Entry: ViewEntry{Type: "ticket"},
						Traverse: []ViewTraverse{
							{From: "nonexistent", Follow: "blocks", CollectAs: "blocked"},
						},
					},
				},
			},
			want: []string{`unknown collection "nonexistent" in from`},
		},
		// typo: block vs blocks
		{
			name: "ViewTraverseUnknownRelation",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"test": {
						Entry: ViewEntry{Type: "ticket"},
						Traverse: []ViewTraverse{
							{From: "entry", Follow: "block", CollectAs: "blocked"}, // typo: block vs blocks
						},
					},
				},
			},
			want: []string{`unknown relation "block"`, `did you mean "blocks"`},
		},
		{
			name: "ViewTraverseMissingFollowOrFollowIncoming",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"test": {
						Entry: ViewEntry{Type: "ticket"},
						Traverse: []ViewTraverse{
							{From: "entry", CollectAs: "blocked"},
						},
					},
				},
			},
			want: []string{"must specify either follow or follow_incoming"},
		},
		{
			name: "ViewTraverseBothFollowAndFollowIncoming",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"test": {
						Entry: ViewEntry{Type: "ticket"},
						Traverse: []ViewTraverse{
							{From: "entry", Follow: "blocks", FollowIncoming: "blocks", CollectAs: "blocked"},
						},
					},
				},
			},
			want: []string{"cannot specify both follow and follow_incoming"},
		},
		{
			name: "ViewTraverseMissingCollectAs",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"test": {
						Entry: ViewEntry{Type: "ticket"},
						Traverse: []ViewTraverse{
							{From: "entry", Follow: "blocks"},
						},
					},
				},
			},
			want: []string{"must specify collect_as"},
		},
		{
			name: "ViewSectionUnknownSource",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"test": {
						Entry: ViewEntry{Type: "ticket"},
						Sections: []ViewSection{
							{Source: "nonexistent", Display: "table"},
						},
					},
				},
			},
			want: []string{`unknown collection "nonexistent" in source`},
		},
		{
			name: "ViewSectionInvalidDisplay",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"test": {
						Entry: ViewEntry{Type: "ticket"},
						Sections: []ViewSection{
							{Source: "entry", Display: "grid"},
						},
					},
				},
			},
			want: []string{`invalid display mode "grid"`},
		},
		{
			name: "ViewSectionUnknownFieldProperty",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"test": {
						Entry: ViewEntry{Type: "ticket"},
						Sections: []ViewSection{
							{Source: "entry", Display: "properties", Fields: []ViewSectionField{{Property: "unknown_prop"}}},
						},
					},
				},
			},
			want: []string{`property "unknown_prop" not in entity`},
		},
		{
			name: "DashboardInvalidDisplay",
			cfg: &Config{
				Dashboard: &DashboardConfig{
					Cards: []DashboardCard{
						{Title: "Test", Display: "pie"},
					},
				},
			},
			want: []string{`invalid display mode "pie"`},
		},
		{
			name: "DashboardBreakdownMissingGroupBy",
			cfg: &Config{
				Dashboard: &DashboardConfig{
					Cards: []DashboardCard{
						{Title: "Test", Display: "breakdown"},
					},
				},
			},
			want: []string{"uses breakdown display but has no group_by"},
		},
		{
			name: "DashboardTableMissingColumns",
			cfg: &Config{
				Dashboard: &DashboardConfig{
					Cards: []DashboardCard{
						{Title: "Test", Display: "table"},
					},
				},
			},
			want: []string{"uses table display but has no columns"},
		},
		{
			name: "CommandMissingLabel",
			cfg: &Config{
				Commands: map[string]CommandConfig{
					"test": {Script: "echo hello", Context: "global"},
				},
			},
			want: []string{`command "test": label is required`},
		},
		{
			name: "CommandMissingScript",
			cfg: &Config{
				Commands: map[string]CommandConfig{
					"test": {Label: "Test", Context: "global"},
				},
			},
			want: []string{`command "test": script is required`},
		},
		{
			name: "CommandInvalidContext",
			cfg: &Config{
				Commands: map[string]CommandConfig{
					"test": {Label: "Test", Script: "echo", Context: "anywhere"},
				},
			},
			want: []string{`invalid context "anywhere"`},
		},
		{
			name: "CommandUnknownAvailableOnView",
			cfg: &Config{
				Commands: map[string]CommandConfig{
					"test": {
						Label:       "Test",
						Script:      "echo",
						Context:     "view",
						AvailableOn: &CommandScope{Views: []string{"unknown_view"}},
					},
				},
			},
			want: []string{`references unknown view "unknown_view"`},
		},
		{
			name: "StyleUnknownType",
			cfg: &Config{
				Styles: map[string]map[string]string{
					"unknown_type": {"value": "blue"},
				},
			},
			want: []string{`type "unknown_type" is not defined in metamodel`},
		},
		{
			name: "NavigationUnknownList",
			cfg: &Config{
				Navigation: []NavigationEntry{
					{Label: "Test", List: "unknown_list"},
				},
			},
			want: []string{`references unknown list "unknown_list"`},
		},
		{
			name: "NavigationNestedGroups",
			cfg: &Config{
				Navigation: []NavigationEntry{
					{
						NavGroup: NavGroup{
							Group: "Outer",
							Items: []NavigationEntry{
								{NavGroup: NavGroup{Group: "Inner"}},
							},
						},
					},
				},
			},
			want: []string{"nested groups are not supported"},
		},
		{
			name: "FilterControlMissingPropertyAndRelation",
			cfg: &Config{
				Lists: map[string]List{
					"test": {
						EntityType:     "ticket",
						FilterControls: []FilterControl{{}},
					},
				},
			},
			want: []string{"must specify either property or relation"},
		},
		{
			name: "FilterControlUnknownRelation",
			cfg: &Config{
				Lists: map[string]List{
					"test": {
						EntityType:     "ticket",
						FilterControls: []FilterControl{{Relation: "unknown_rel"}},
					},
				},
			},
			want: []string{`references unknown relation "unknown_rel"`},
		},
		{
			name: "KanbanFilterControlMissingPropertyAndRelation",
			cfg: &Config{
				Kanbans: map[string]Kanban{
					"test": {
						EntityType:     "ticket",
						ColumnProperty: "status",
						FilterControls: []FilterControl{{}},
					},
				},
			},
			want: []string{"must specify either property or relation"},
		},
		{
			name: "KanbanFilterControlUnknownRelation",
			cfg: &Config{
				Kanbans: map[string]Kanban{
					"test": {
						EntityType:     "ticket",
						ColumnProperty: "status",
						FilterControls: []FilterControl{{Relation: "unknown_rel"}},
					},
				},
			},
			want: []string{`references unknown relation "unknown_rel"`},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			meta := testMetamodel()
			err := ValidateConfig([]byte(`version: "1.0"`), tc.cfg, meta)
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %v, want it to contain %q", err, want)
				}
			}
		})
	}
}

func TestValidateConfig_Accepts(t *testing.T) {
	tests := []struct {
		name string
		cfg  *Config
	}{
		{
			name: "StyleValidCustomType",
			cfg: &Config{
				Styles: map[string]map[string]string{
					"status":   {"open": "blue"},
					"priority": {"high": "red"},
				},
			},
		},
		{
			name: "ViewTraverseWildcardFrom",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"test": {
						Entry: ViewEntry{Type: "ticket"},
						Traverse: []ViewTraverse{
							{From: "entry", Follow: "blocks", CollectAs: "blocked"},
							{From: "*", Follow: "belongs-to", CollectAs: "categories"},
						},
						Sections: []ViewSection{
							{Source: "categories", Display: "list"},
						},
					},
				},
			},
		},
		{
			name: "ViewSectionUsesPreviousCollectAs",
			cfg: &Config{
				Views: map[string]ViewConfig{
					"test": {
						Entry: ViewEntry{Type: "ticket"},
						Traverse: []ViewTraverse{
							{From: "entry", Follow: "blocks", CollectAs: "blocked"},
						},
						Sections: []ViewSection{
							{Source: "blocked", Display: "table", Columns: []ListColumn{{Property: "title"}}},
						},
					},
				},
			},
		},
		{
			name: "FilterControlValidRelation",
			cfg: &Config{
				Lists: map[string]List{
					"test": {
						EntityType:     "ticket",
						FilterControls: []FilterControl{{Relation: "belongs-to"}},
					},
				},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			meta := testMetamodel()
			err := ValidateConfig([]byte(`version: "1.0"`), tc.cfg, meta)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// BUG-FB0LN8: clear_when_hidden is allowlist-validated so a typo cannot
// silently resolve to a destructive default.
func TestValidateConfig_ClearWhenHiddenAllowlist(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "no", value: "no"},
		{name: "yes", value: "yes"},
		// TKT-7S5735 landed the propose/commit seam, so "confirm" is now a
		// real policy rather than a promise. The typo cases below still
		// matter: "confrim" must never silently resolve to a destructive
		// default.
		{name: "confirm", value: "confirm"},
		{name: "empty means default", value: ""},
		{name: "off is rejected", value: "off", wantErr: true},
		{name: "false is rejected", value: "false", wantErr: true},
		{name: "true is rejected", value: "true", wantErr: true},
		{name: "typo is rejected", value: "confrim", wantErr: true},
		{name: "never is rejected", value: "never", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{
				Forms: map[string]Form{
					"test": {
						EntityType: "ticket",
						Fields: []FormField{{
							Property:        "assignee",
							VisibleWhen:     "form.status == 'open'",
							ClearWhenHidden: tc.value,
						}},
					},
				},
			}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel())
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for clear_when_hidden %q", tc.value)
				}
				if !strings.Contains(err.Error(), "invalid clear_when_hidden") {
					t.Errorf("expected allowlist error, got: %v", err)
				}
				return
			}
			if err != nil {
				t.Errorf("clear_when_hidden %q should be valid, got: %v", tc.value, err)
			}
		})
	}
}

// The checks must reach STEP-NESTED fields too — a wizard step hiding is the
// motivating case for clear_when_hidden, so validating only top-level
// form.Fields would miss exactly the configs most likely to use it.
func TestValidateConfig_ClearWhenHiddenValidatedInWizardSteps(t *testing.T) {
	cfg := &Config{
		Forms: map[string]Form{
			"test": {
				EntityType: "ticket",
				Steps: []FormStep{{
					Title: "Assignment",
					Fields: []FormField{{
						Property:        "assignee",
						VisibleWhen:     "form.status == 'open'",
						ClearWhenHidden: "off", // invalid
					}},
				}},
			},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel())
	if err == nil {
		t.Fatal("expected error for invalid clear_when_hidden on a step field")
	}
	if !strings.Contains(err.Error(), "invalid clear_when_hidden") {
		t.Errorf("expected allowlist error, got: %v", err)
	}
	if !strings.Contains(err.Error(), "step[0]") {
		t.Errorf("expected the error to locate the step, got: %v", err)
	}
}

// clear_when_hidden without visible_when can never fire — flag it as a
// config mistake rather than letting it sit there looking meaningful.
func TestValidateConfig_ClearWhenHiddenRequiresVisibleWhen(t *testing.T) {
	cfg := &Config{
		Forms: map[string]Form{
			"test": {
				EntityType: "ticket",
				Fields:     []FormField{{Property: "assignee", ClearWhenHidden: "yes"}},
			},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel())
	if err == nil {
		t.Fatal("expected error for clear_when_hidden without visible_when")
	}
	if !strings.Contains(err.Error(), "neither it nor its step has a visible_when") {
		t.Errorf("expected without-visible_when error, got: %v", err)
	}
}

// A field on a CONDITIONAL STEP can be hidden without a visible_when of its
// own — the step hides it. clear_when_hidden is meaningful there, so the
// "would never apply" check must not fire. Caught while building the demo
// project: the naive rule rejected a perfectly valid wizard config.
func TestValidateConfig_ClearWhenHiddenInheritsStepVisibility(t *testing.T) {
	cfg := &Config{
		Forms: map[string]Form{
			"test": {
				EntityType: "ticket",
				Steps: []FormStep{{
					Title:       "Assignment",
					VisibleWhen: "form.status == 'open'", // the step hides the field
					Fields: []FormField{{
						Property:        "assignee",
						ClearWhenHidden: "yes", // no field-level visible_when
					}},
				}},
			},
		},
	}
	if err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel()); err != nil {
		t.Errorf("a field on a conditional step may set clear_when_hidden, got: %v", err)
	}
}

// ...but a field on an UNCONDITIONAL step still can't: nothing would ever hide it.
func TestValidateConfig_ClearWhenHiddenOnUnconditionalStepRejected(t *testing.T) {
	cfg := &Config{
		Forms: map[string]Form{
			"test": {
				EntityType: "ticket",
				Steps: []FormStep{{
					Title: "Assignment", // no visible_when
					Fields: []FormField{{
						Property:        "assignee",
						ClearWhenHidden: "yes",
					}},
				}},
			},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel())
	if err == nil {
		t.Fatal("expected error: neither the field nor its step can hide it")
	}
	if !strings.Contains(err.Error(), "neither it nor its step has a visible_when") {
		t.Errorf("expected without-visible_when error, got: %v", err)
	}
}

// The YAML footgun: bare `no`/`yes` are booleans under YAML 1.1. yaml.v3
// uses the 1.2 core schema and the field is typed string, so they decode as
// the literal text and land in the allowlist as written. Pinned because a
// regression here would turn `clear_when_hidden: no` into the empty string —
// which still means "no" today, but would silently drift if the default ever
// changed.
func TestFormField_ClearWhenHiddenYAMLScalars(t *testing.T) {
	tests := []struct{ in, want string }{
		{"clear_when_hidden: no", "no"},
		{"clear_when_hidden: yes", "yes"},
		{`clear_when_hidden: "no"`, "no"},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			var f FormField
			if err := yaml.Unmarshal([]byte(tc.in), &f); err != nil {
				t.Fatalf("unmarshal %q: %v", tc.in, err)
			}
			if f.ClearWhenHidden != tc.want {
				t.Errorf("got %q, want %q", f.ClearWhenHidden, tc.want)
			}
			if !ValidClearWhenHidden[f.ClearWhenHidden] {
				t.Errorf("%q decoded to %q which is not in the allowlist", tc.in, f.ClearWhenHidden)
			}
		})
	}
}

// inverseTestMetamodel parses a metamodel via the real loader so
// inverseOwners is populated — needed for tests that exercise the
// inverse-name and wrong-side branches in validateForms.
func inverseTestMetamodel(t *testing.T) *metamodel.Metamodel {
	t.Helper()
	yaml := `version: "1.0"
types:
  entity_status:
    values: [open, closed]
    default: open
entities:
  from_entity:
    label: From
    id_prefix: "FROM-"
    properties:
      title:
        type: string
        required: true
      status:
        type: entity_status
  to_entity:
    label: To
    id_prefix: "TO-"
    properties:
      title:
        type: string
        required: true
      status:
        type: entity_status
  other_entity:
    label: Other
    id_prefix: "OTH-"
    properties:
      title:
        type: string
        required: true
relations:
  connects_to:
    label: connects to
    from: [from_entity]
    to: [to_entity]
    inverse: connects_from
  multi_source:
    label: multi source
    from: [from_entity, other_entity]
    to: [to_entity]
  depends_on:
    label: depends on
    from: [from_entity]
    to: [from_entity]
`
	m, err := metamodel.Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("parse inverse test metamodel: %v", err)
	}
	return m
}

func TestValidateConfig_FormRelationInverseName(t *testing.T) {
	meta := inverseTestMetamodel(t)
	cfg := &Config{
		Forms: map[string]Form{
			"edit_to": {
				EntityType: "to_entity",
				Relations:  []FormRelation{{Relation: "connects_from"}},
			},
		},
	}

	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil {
		t.Fatal("expected error for inverse-name relation")
	}
	msg := err.Error()
	// Error must identify the inverse name and point the user at the
	// canonical relation plus direction: incoming.
	if !strings.Contains(msg, `"connects_from"`) {
		t.Errorf("expected error to mention inverse name, got: %v", err)
	}
	if !strings.Contains(msg, `"connects_to"`) {
		t.Errorf("expected error to point at canonical name, got: %v", err)
	}
	if !strings.Contains(msg, "direction: incoming") {
		t.Errorf("expected error to mention direction: incoming, got: %v", err)
	}
}

func TestValidateConfig_FormRelationToSide_InfersIncoming(t *testing.T) {
	meta := inverseTestMetamodel(t)
	// to_entity is ONLY on the TO side of connects_to, so an absent direction
	// has exactly one correct answer and is inferred as incoming rather than
	// defaulting to outgoing and being reported as wrong-side.
	cfg := &Config{
		Forms: map[string]Form{
			"edit_to": {
				EntityType: "to_entity",
				Relations:  []FormRelation{{Relation: "connects_to"}},
			},
		},
	}

	if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
		t.Fatalf("expected an unambiguous to-side binding to infer incoming, got: %v", err)
	}
}

func TestValidateConfig_FormRelationWrongSide_HintsWhenDirectionExplicit(t *testing.T) {
	meta := inverseTestMetamodel(t)
	// Explicit outgoing with the form entity on the TO side. The author wrote a
	// direction and picked the wrong one, so flipping it is the actionable fix
	// and the message says so. (An ABSENT direction cannot reach here for this
	// shape — inference would have resolved it to incoming.)
	cfg := &Config{
		Forms: map[string]Form{
			"edit_to": {
				EntityType: "to_entity",
				Relations:  []FormRelation{{Relation: "connects_to", Direction: DirectionOutgoing}},
			},
		},
	}

	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil {
		t.Fatal("expected error for form entity not on the source side")
	}
	msg := err.Error()
	if !strings.Contains(msg, `"to_entity"`) {
		t.Errorf("expected error to mention form entity type, got: %v", err)
	}
	if !strings.Contains(msg, "direction: incoming") {
		t.Errorf("expected hint to suggest flipping to incoming, got: %v", err)
	}
}

func TestValidateConfig_FormRelationIncomingWrongSide(t *testing.T) {
	meta := inverseTestMetamodel(t)
	// from_entity is the SOURCE side; declaring direction: incoming on it
	// for connects_to is a configuration error.
	cfg := &Config{
		Forms: map[string]Form{
			"edit_from": {
				EntityType: "from_entity",
				Relations:  []FormRelation{{Relation: "connects_to", Direction: DirectionIncoming}},
			},
		},
	}

	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil {
		t.Fatal("expected error for direction: incoming on the source side")
	}
	if !strings.Contains(err.Error(), `"from_entity"`) {
		t.Errorf("expected error to mention form entity type, got: %v", err)
	}
}

func TestValidateConfig_FormRelationCorrectSide(t *testing.T) {
	meta := inverseTestMetamodel(t)
	// from_entity → connects_to (outgoing default) is the correct shape.
	// to_entity   → connects_to with direction: incoming is also correct.
	cfg := &Config{
		Forms: map[string]Form{
			"edit_from": {
				EntityType: "from_entity",
				Relations:  []FormRelation{{Relation: "connects_to"}},
			},
			"edit_to": {
				EntityType: "to_entity",
				Relations:  []FormRelation{{Relation: "connects_to", Direction: DirectionIncoming}},
			},
		},
	}

	if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
		t.Errorf("expected valid config to pass, got: %v", err)
	}
}

func TestValidateConfig_FormRelationMultiSourceSide(t *testing.T) {
	meta := inverseTestMetamodel(t)
	// multi_source allows from_entity OR other_entity as the source.
	// Both should pass when used as the form entity with outgoing default.
	cfg := &Config{
		Forms: map[string]Form{
			"edit_from": {
				EntityType: "from_entity",
				Relations:  []FormRelation{{Relation: "multi_source"}},
			},
			"edit_other": {
				EntityType: "other_entity",
				Relations:  []FormRelation{{Relation: "multi_source"}},
			},
		},
	}

	if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
		t.Errorf("expected valid config with multi-type source to pass, got: %v", err)
	}
}

func TestValidateConfig_WizardStepsValid(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Forms: map[string]Form{
			"wizard": {
				EntityType: "ticket",
				Steps: []FormStep{
					{Title: "Basics", Fields: []FormField{{Property: "title"}}},
					{
						Title:       "Details",
						VisibleWhen: "form.status == 'open'",
						Fields:      []FormField{{Property: "priority", RequiredWhen: "form.status == 'open'"}},
						Relations:   []FormRelation{{Relation: "blocks", Direction: "outgoing", Widget: "select"}},
					},
				},
			},
		},
	}

	if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
		t.Fatalf("expected valid wizard form, got: %v", err)
	}
}

// TestValidateConfig_ListExportRenderShape covers the shape half of
// export_render validation. Existence on disk is checked at app construction,
// where the project root is known.
func TestValidateConfig_ListExportRenderShape(t *testing.T) {
	tests := []struct {
		name    string
		script  string
		wantErr string
	}{
		{
			name:    "non-lua extension rejected",
			script:  "docs/report.sh",
			wantErr: `list "test": export_render must be a .lua script path`,
		},
		{
			name:    "traversal rejected",
			script:  "../../etc/evil.lua",
			wantErr: `list "test": export_render must be a local path`,
		},
		{
			name:   "valid script accepted",
			script: "docs/report.lua",
		},
		{
			name:   "empty means built-in table",
			script: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			meta := testMetamodel()
			cfg := &Config{
				Lists: map[string]List{
					"test": {EntityType: "ticket", ExportRender: tc.script},
				},
			}

			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error for export_render %q", tc.script)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("want error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

// TestValidateConfig_ListExportRenderWithoutColumns pins that a list carrying
// only an export_render (no columns) is valid — the script renders whatever it
// likes, so requiring columns would be wrong.
func TestValidateConfig_ListExportRenderWithoutColumns(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Lists: map[string]List{
			"test": {EntityType: "ticket", ExportRender: "docs/report.lua"},
		},
	}

	if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
		t.Fatalf("a columns-less list with export_render must be valid, got: %v", err)
	}
}

// TestValidateConfig_DocumentedFilterOperatorsAccepted pins the full
// documented operator set (docs/data-entry.md "Static Filters") so the
// validator can't drift from the docs/SPA/API again — `in` and `~` were
// documented and evaluable but rejected here until this test existed.
func TestValidateConfig_DocumentedFilterOperatorsAccepted(t *testing.T) {
	meta := testMetamodel()
	for _, op := range []string{"=", "==", "!=", "~", "<", "<=", ">", ">=", "in"} {
		cfg := &Config{
			Lists: map[string]List{
				"test": {
					EntityType: "ticket",
					Filters:    []FilterConfig{{Property: "status", Operator: op, Value: "x"}},
				},
			},
		}
		if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
			t.Errorf("operator %q: expected valid, got: %v", op, err)
		}
	}
}

func TestValidateConfig_ViewsDuplicateEntryType(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Views: map[string]ViewConfig{
			"ticket_a": {Entry: ViewEntry{Type: "ticket"}},
			"ticket_b": {Entry: ViewEntry{Type: "ticket"}},
		},
	}

	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil {
		t.Fatal("expected error for duplicate view entry types")
	}
	msg := err.Error()
	// Both view IDs must appear so the project owner can locate them.
	if !strings.Contains(msg, "ticket_a") || !strings.Contains(msg, "ticket_b") {
		t.Errorf("expected error to list both duplicate view IDs, got: %v", err)
	}
	if !strings.Contains(msg, `entity type "ticket"`) {
		t.Errorf("expected error to name the conflicting entity type, got: %v", err)
	}
}

// TestValidateConfig_ViewSectionRelatedDisplay pins that `display: related`
// loads and, like `list`, renders `fields` (TKT-QO14GB).
func TestValidateConfig_ViewSectionRelatedDisplay(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Views: map[string]ViewConfig{
			"test": {
				Entry: ViewEntry{Type: "ticket"},
				Sections: []ViewSection{
					{Source: "entry", Display: DisplayRelated, Fields: []ViewSectionField{{Property: "title"}}},
				},
			},
		},
	}
	if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
		t.Fatalf("display: related rejected: %v", err)
	}
	if !sectionDisplayModesRenderingFields[DisplayRelated] {
		t.Error("display: related must render fields")
	}
}

func TestValidateConfig_MultipleErrors(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Forms: map[string]Form{
			"test": {EntityType: "unknown1"},
		},
		Lists: map[string]List{
			"test": {EntityType: "unknown2"},
		},
	}

	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil {
		t.Fatal("expected multiple errors")
	}

	var configErr *ConfigValidationError
	if !errors.As(err, &configErr) {
		t.Fatalf("expected ConfigValidationError, got %T", err)
	}
	if len(configErr.Errors) != 2 {
		t.Errorf("expected 2 errors, got %d: %v", len(configErr.Errors), configErr.Errors)
	}
}

// TestValidateConfig_Documents is a table-driven sweep of DocumentConfig
// validation. Covers the {command, script} mutual-exclusion rule and the
// two document kinds (entity-anchored vs standalone).
//
// entity_type used to be unconditionally required; TKT-M1AX6P made an empty
// entity_type mean "standalone document" instead. RR-1FA8W's underlying risk —
// that relaxing one field's required-ness silently drops a sibling rule — still
// applies, so the renderer cases below assert that a standalone document is
// still held to the {command, script} rule rather than skipping validation
// wholesale.
func TestValidateConfig_Documents(t *testing.T) {
	meta := testMetamodel()

	// A minimal valid form so doc.edit.form references resolve.
	editForm := Form{EntityType: "ticket", Title: "Edit Requirement", Mode: "edit"}

	cases := []struct {
		name    string
		doc     DocumentConfig
		wantErr string // substring that must appear; "" means expect success
	}{
		{
			name:    "only command is valid",
			doc:     DocumentConfig{Command: []string{"render.sh"}, EntityType: "ticket"},
			wantErr: "",
		},
		{
			name:    "only script is valid",
			doc:     DocumentConfig{Script: "docs/render.lua", EntityType: "ticket"},
			wantErr: "",
		},
		{
			name:    "both command and script is an error",
			doc:     DocumentConfig{Command: []string{"render.sh"}, Script: "docs/render.lua", EntityType: "ticket"},
			wantErr: "mutually exclusive",
		},
		// --- allow_acl_bypass (TKT-Y3JVFK) ---
		{
			name: "elevated read with permission is valid",
			doc: DocumentConfig{
				Script:         "docs/benchmark.lua",
				AllowACLBypass: metamodel.ACLBypassRead,
				Permission:     "report:sales",
			},
			wantErr: "",
		},
		{
			// Elevation is allowed on an entity-anchored document too; both
			// gates then apply (the per-entity read gate AND the permission).
			name: "elevated read on an entity-anchored document is valid",
			doc: DocumentConfig{
				Script:         "docs/benchmark.lua",
				EntityType:     "ticket",
				AllowACLBypass: metamodel.ACLBypassRead,
				Permission:     "report:sales",
			},
			wantErr: "",
		},
		{
			// The load-bearing rule: without a permission an elevated render
			// serves everything the script reads to every principal.
			name: "elevated without permission is an error",
			doc: DocumentConfig{
				Script:         "docs/benchmark.lua",
				AllowACLBypass: metamodel.ACLBypassRead,
			},
			wantErr: "permission is required when allow_acl_bypass is set",
		},
		{
			name: "elevated write is an error",
			doc: DocumentConfig{
				Script:         "docs/benchmark.lua",
				AllowACLBypass: metamodel.ACLBypassWrite,
				Permission:     "report:sales",
			},
			wantErr: "a render is a GET",
		},
		{
			name: "elevated read+write is an error",
			doc: DocumentConfig{
				Script:         "docs/benchmark.lua",
				AllowACLBypass: metamodel.ACLBypassReadWrite,
				Permission:     "report:sales",
			},
			wantErr: "a render is a GET",
		},
		{
			// A command renderer never sees the Lua bindings elevation
			// unlocks, so declaring it names a capability that cannot apply.
			name: "elevated command renderer is an error",
			doc: DocumentConfig{
				Command:        []string{"render.sh"},
				AllowACLBypass: metamodel.ACLBypassRead,
				Permission:     "report:sales",
			},
			wantErr: "applies only to a script renderer",
		},
		{
			// The overwhelmingly common case must stay unaffected: no
			// elevation means no permission requirement.
			name:    "unelevated document needs no permission",
			doc:     DocumentConfig{Script: "docs/render.lua", EntityType: "ticket"},
			wantErr: "",
		},
		{
			name:    "neither command nor script is an error",
			doc:     DocumentConfig{EntityType: "ticket"},
			wantErr: "one of command or script must be set",
		},
		{
			// Omitting entity_type is no longer an error — it declares a
			// standalone document (TKT-M1AX6P).
			name:    "standalone with command is valid",
			doc:     DocumentConfig{Command: []string{"render.sh"}},
			wantErr: "",
		},
		{
			name:    "standalone with script is valid",
			doc:     DocumentConfig{Script: "docs/render.lua"},
			wantErr: "",
		},
		{
			// RR-1FA8W guard: relaxing entity_type must not disable the
			// sibling {command, script} rules for standalone documents.
			name:    "standalone with neither command nor script is an error",
			doc:     DocumentConfig{},
			wantErr: "one of command or script must be set",
		},
		{
			name:    "standalone with both command and script is an error",
			doc:     DocumentConfig{Command: []string{"render.sh"}, Script: "docs/render.lua"},
			wantErr: "mutually exclusive",
		},
		{
			name:    "standalone with a permission is valid",
			doc:     DocumentConfig{Script: "docs/render.lua", Permission: "report:sales"},
			wantErr: "",
		},
		{
			// An edit button navigates to a form for the document's entity;
			// a standalone document has none.
			name: "standalone with an edit block is an error",
			doc: DocumentConfig{
				Script: "docs/render.lua",
				Edit:   &DocumentEdit{Form: "edit_req", Label: "Edit"},
			},
			wantErr: "edit is not supported without entity_type",
		},
		{
			name: "edit block with valid form and label",
			doc: DocumentConfig{
				Command:    []string{"render.sh"},
				EntityType: "ticket",
				Edit:       &DocumentEdit{Form: "edit_req", Label: "Edit requirement"},
			},
			wantErr: "",
		},
		{
			name: "edit.form references unknown form",
			doc: DocumentConfig{
				Command:    []string{"render.sh"},
				EntityType: "ticket",
				Edit:       &DocumentEdit{Form: "bogus", Label: "Edit"},
			},
			wantErr: `edit.form references unknown form "bogus"`,
		},
		{
			name: "edit.form empty when edit block is set",
			doc: DocumentConfig{
				Command:    []string{"render.sh"},
				EntityType: "ticket",
				Edit:       &DocumentEdit{Form: "", Label: "Edit"},
			},
			wantErr: "edit.form is required when edit is set",
		},
		{
			name: "edit.label empty when edit block is set",
			doc: DocumentConfig{
				Command:    []string{"render.sh"},
				EntityType: "ticket",
				Edit:       &DocumentEdit{Form: "edit_req", Label: ""},
			},
			wantErr: "edit.label is required when edit is set",
		},
		{
			name: "edit block with script renderer",
			doc: DocumentConfig{
				Script:     "docs/render.lua",
				EntityType: "ticket",
				Edit:       &DocumentEdit{Form: "edit_req", Label: "Edit"},
			},
			wantErr: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{
				Documents: map[string]DocumentConfig{"spec": tc.doc},
				Forms:     map[string]Form{"edit_req": editForm},
			}
			err := ValidateConfig(nil, cfg, meta)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected success, got error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error to contain %q, got: %s", tc.wantErr, err.Error())
			}
		})
	}
}

// TestValidateConfig_DocumentsEditBothEmpty pins the contract that an empty
// DocumentEdit produces both error messages. The independent if-branches in
// validateDocuments are correct only if both fire for `Edit: &DocumentEdit{}`.
func TestValidateConfig_DocumentsEditBothEmpty(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Documents: map[string]DocumentConfig{
			"spec": {
				Command:    []string{"render.sh"},
				EntityType: "ticket",
				Edit:       &DocumentEdit{}, // both fields empty
			},
		},
	}
	err := ValidateConfig(nil, cfg, meta)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
	msg := err.Error()
	if !strings.Contains(msg, "edit.form is required when edit is set") {
		t.Errorf("expected edit.form error, got: %s", msg)
	}
	if !strings.Contains(msg, "edit.label is required when edit is set") {
		t.Errorf("expected edit.label error, got: %s", msg)
	}
}

// TestValidateConfig_DocumentsEditFormSuggestion verifies the typo-suggestion
// path matches list.edit_form's user-facing wording.
func TestValidateConfig_DocumentsEditFormSuggestion(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Documents: map[string]DocumentConfig{
			"spec": {
				Command:    []string{"render.sh"},
				EntityType: "ticket",
				Edit:       &DocumentEdit{Form: "EDIT_TICKET", Label: "Edit"},
			},
		},
		Forms: map[string]Form{"edit_ticket": {EntityType: "ticket", Title: "Edit"}},
	}
	err := ValidateConfig(nil, cfg, meta)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
	if !strings.Contains(err.Error(), `did you mean "edit_ticket"`) {
		t.Errorf("expected typo suggestion, got: %s", err.Error())
	}
}

func TestConfigValidationError_SingleError(t *testing.T) {
	err := &ConfigValidationError{Errors: []string{"single error"}}
	if err.Error() != "single error" {
		t.Errorf("expected 'single error', got %q", err.Error())
	}
}

func TestConfigValidationError_MultipleErrors(t *testing.T) {
	err := &ConfigValidationError{Errors: []string{"error 1", "error 2"}}
	expected := "data-entry config validation errors:\n  - error 1\n  - error 2"
	if err.Error() != expected {
		t.Errorf("expected %q, got %q", expected, err.Error())
	}
}

func TestValidateActions_Errors(t *testing.T) {
	tests := []struct {
		name string
		cfg  *Config
		want string
	}{
		{
			name: "NeitherSetNorScript",
			cfg: &Config{
				Actions: map[string]Action{"foo": {}},
			},
			want: "neither script, set nor llm",
		},
		{
			name: "BothSetAndScript",
			cfg: &Config{
				Actions: map[string]Action{
					"foo": {Script: "x.lua", Set: map[string]string{"status": "closed"}},
				},
			},
			want: "both script and set",
		},
		{
			name: "PathTraversal",
			cfg: &Config{
				Actions: map[string]Action{"foo": {Script: "../etc/passwd.lua"}},
			},
			want: "local path",
		},
		{
			name: "WrongExtension",
			cfg: &Config{
				Actions: map[string]Action{"foo": {Script: "script.txt"}},
			},
			want: ".lua",
		},
		{
			name: "DuplicateKeysInList",
			cfg: &Config{
				Actions: map[string]Action{
					"act1": {Label: "One", Key: "d", Set: map[string]string{"status": "closed"}},
					"act2": {Label: "Two", Key: "d", Set: map[string]string{"status": "open"}},
				},
				Lists: map[string]List{
					"tickets": {
						EntityType:  "ticket",
						Columns:     []ListColumn{{Property: "title"}},
						ListActions: ListActions{Actions: []string{"act1", "act2"}},
					},
				},
			},
			want: "duplicate key",
		},
		{
			name: "UnknownActionRef",
			cfg: &Config{
				Lists: map[string]List{
					"tickets": {
						EntityType:  "ticket",
						Columns:     []ListColumn{{Property: "title"}},
						ListActions: ListActions{Actions: []string{"nonexistent"}},
					},
				},
			},
			want: "unknown action",
		},
		{
			name: "MissingLabelInList",
			cfg: &Config{
				Actions: map[string]Action{
					"act": {Key: "d", Set: map[string]string{"status": "closed"}},
				},
				Lists: map[string]List{
					"tickets": {
						EntityType:  "ticket",
						Columns:     []ListColumn{{Property: "title"}},
						ListActions: ListActions{Actions: []string{"act"}},
					},
				},
			},
			want: "must have a label",
		},
		{
			name: "MissingKeyInList",
			cfg: &Config{
				Actions: map[string]Action{
					"act": {Label: "Done", Set: map[string]string{"status": "closed"}},
				},
				Lists: map[string]List{
					"tickets": {
						EntityType:  "ticket",
						Columns:     []ListColumn{{Property: "title"}},
						ListActions: ListActions{Actions: []string{"act"}},
					},
				},
			},
			want: "must have a key",
		},
		{
			name: "UnknownPropertyInSet",
			cfg: &Config{
				Actions: map[string]Action{
					"act": {Label: "Done", Key: "d", Set: map[string]string{"nonexistent": "val"}},
				},
				Lists: map[string]List{
					"tickets": {
						EntityType:  "ticket",
						Columns:     []ListColumn{{Property: "title"}},
						ListActions: ListActions{Actions: []string{"act"}},
					},
				},
			},
			want: "unknown property",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			meta := testMetamodel()
			err := ValidateConfig([]byte(`version: "1.0"`), tc.cfg, meta)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestValidateActions_Accepts(t *testing.T) {
	tests := []struct {
		name string
		cfg  *Config
	}{
		{
			name: "ValidScript",
			cfg: &Config{
				Actions: map[string]Action{
					"today_note": {Script: "today.lua"},
					"find_or_create": {
						Script: "find-or-create.lua",
						Params: map[string]string{"entity_type": "ticket"},
					},
				},
			},
		},
		{
			name: "ValidSet",
			cfg: &Config{
				Actions: map[string]Action{
					"mark-done": {
						Label: "Done",
						Key:   "d",
						Set:   map[string]string{"status": "closed"},
					},
				},
				Lists: map[string]List{
					"tickets": {
						EntityType:  "ticket",
						Columns:     []ListColumn{{Property: "title"}},
						ListActions: ListActions{Actions: []string{"mark-done"}},
					},
				},
			},
		},
		// Script-only actions (sidebar) don't need key/label when not referenced by a list
		{
			name: "ScriptActionWithoutKeyLabel",
			cfg: &Config{
				Actions: map[string]Action{
					"sidebar-action": {Script: "do-stuff.lua"},
				},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			meta := testMetamodel()
			err := ValidateConfig([]byte(`version: "1.0"`), tc.cfg, meta)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestValidAppID(t *testing.T) {
	valid := []string{"dash", "ticket-counter", "a", "a_b-c", strings.Repeat("a", 64)}
	for _, id := range valid {
		if !ValidAppID(id) {
			t.Errorf("ValidAppID(%q) = false, want true", id)
		}
	}
	invalid := []string{"", "Dash", "has space", "has.dot", "has/slash", "..", strings.Repeat("a", 65)}
	for _, id := range invalid {
		if ValidAppID(id) {
			t.Errorf("ValidAppID(%q) = true, want false", id)
		}
	}
}

func TestValidateActions_InvalidID(t *testing.T) {
	meta := testMetamodel()
	tests := []string{"Today_Note", "today note", "today/note", "today..note", "x" + strings.Repeat("y", 64)}
	for _, id := range tests {
		t.Run(id, func(t *testing.T) {
			cfg := &Config{
				Actions: map[string]Action{id: {Script: "x.lua"}},
			}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if err == nil {
				t.Fatalf("expected error for invalid ID %q", id)
			}
		})
	}
}

func TestValidateActions_ReservedKey(t *testing.T) {
	meta := testMetamodel()
	for _, key := range []string{"j", "k", "o", "e", "n", "h", "l"} {
		t.Run(key, func(t *testing.T) {
			cfg := &Config{
				Actions: map[string]Action{
					"act": {Label: "Act", Key: key, Set: map[string]string{"status": "closed"}},
				},
			}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if err == nil || !strings.Contains(err.Error(), "reserved") {
				t.Errorf("expected reserved key error for %q, got: %v", key, err)
			}
		})
	}
}

func TestValidateActions_InvalidKeyFormat(t *testing.T) {
	meta := testMetamodel()
	for _, key := range []string{"dd", "D", "!", " ", "Enter"} {
		t.Run(key, func(t *testing.T) {
			cfg := &Config{
				Actions: map[string]Action{
					"act": {Label: "Act", Key: key, Set: map[string]string{"status": "closed"}},
				},
			}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if err == nil || !strings.Contains(err.Error(), "single lowercase") {
				t.Errorf("expected key format error for %q, got: %v", key, err)
			}
		})
	}
}

func TestValidateNavigation_UnknownAction(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Navigation: []NavigationEntry{
			{Label: "Today", Action: "missing_action"},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil || !strings.Contains(err.Error(), `unknown action "missing_action"`) {
		t.Errorf("expected unknown action error, got: %v", err)
	}
}

func TestValidateNavigation_KnownAction(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Actions: map[string]Action{
			"today_note": {Script: "today.lua"},
		},
		Navigation: []NavigationEntry{
			{Label: "Today", Action: "today_note"},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestValidateNavigation_Document covers the `document:` navigation entry
// (TKT-M1AX6P). Only a standalone document can be a navigation target: an
// entity-anchored one needs an entry id the sidebar cannot supply.
func TestValidateNavigation_Document(t *testing.T) {
	meta := testMetamodel()

	cases := []struct {
		name    string
		docs    map[string]DocumentConfig
		wantErr string // substring; "" means expect success
	}{
		{
			name:    "standalone document is a valid nav target",
			docs:    map[string]DocumentConfig{"sales_review": {Script: "docs/sales.lua"}},
			wantErr: "",
		},
		{
			name:    "unknown document is an error",
			docs:    map[string]DocumentConfig{"other": {Script: "docs/other.lua"}},
			wantErr: `unknown document "sales_review"`,
		},
		{
			name: "entity-anchored document is not a valid nav target",
			docs: map[string]DocumentConfig{
				"sales_review": {Script: "docs/sales.lua", EntityType: "ticket"},
			},
			wantErr: `document "sales_review" has entity_type "ticket"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{
				Documents: tc.docs,
				Navigation: []NavigationEntry{
					{Label: "Verkooprapportage", Document: "sales_review"},
				},
			}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected success, got error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error to contain %q, got: %s", tc.wantErr, err.Error())
			}
		})
	}
}

// TestValidateNavigation_Permission covers `permission:` on a navigation entry
// (TKT-TXDK8U). It is valid on any direct item and rejected on a group: a group
// is a container with no destination, and it already disappears on its own once
// every child is filtered out.
func TestValidateNavigation_Permission(t *testing.T) {
	meta := testMetamodel()

	cases := []struct {
		name    string
		nav     []NavigationEntry
		wantErr string // substring; "" means expect success
	}{
		{
			name:    "permission on a list entry is valid",
			nav:     []NavigationEntry{{Label: "Audit", List: "tickets", Permission: "admin:read"}},
			wantErr: "",
		},
		{
			// Kinds with no config object behind them can be gated too — that
			// is the main reason the field lives on the entry.
			name:    "permission on a settings entry is valid",
			nav:     []NavigationEntry{{Label: "Settings", AppPages: AppPages{Settings: true}, Permission: "admin:settings"}},
			wantErr: "",
		},
		{
			name: "permission on a group is an error",
			nav: []NavigationEntry{
				{NavGroup: NavGroup{Group: "Admin", Items: []NavigationEntry{
					{Label: "Audit", List: "tickets"},
				}}, Permission: "admin:read"},
			},
			wantErr: `group "Admin" cannot have a permission`,
		},
		{
			name: "permission on an item inside a group is valid",
			nav: []NavigationEntry{
				{NavGroup: NavGroup{Group: "Admin", Items: []NavigationEntry{
					{Label: "Audit", List: "tickets", Permission: "admin:read"},
				}}},
			},
			wantErr: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{
				Lists:      map[string]List{"tickets": {EntityType: "ticket"}},
				Navigation: tc.nav,
			}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected success, got error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error to contain %q, got: %s", tc.wantErr, err.Error())
			}
		})
	}
}

func TestValidateNavigation_Open(t *testing.T) {
	meta := testMetamodel()

	cases := []struct {
		name    string
		nav     []NavigationEntry
		wantErr string // substring; "" means expect success
	}{
		{"page", []NavigationEntry{{Label: "All", List: "tickets", NavPlacement: NavPlacement{Open: "page"}}}, ""},
		{"flyout on a list", []NavigationEntry{{Label: "Mine", List: "tickets", NavPlacement: NavPlacement{Open: "flyout"}}}, ""},
		{
			"flyout inside a group",
			[]NavigationEntry{{NavGroup: NavGroup{Group: "Work", Items: []NavigationEntry{
				{Label: "Mine", List: "tickets", NavPlacement: NavPlacement{Open: "flyout"}},
			}}}},
			"",
		},
		{
			"flyout on a non-list entry",
			[]NavigationEntry{{Label: "Settings", AppPages: AppPages{Settings: true}, NavPlacement: NavPlacement{Open: "flyout"}}},
			`navigation "Settings": open: flyout is only supported on a list entry or named dashboard`,
		},
		{
			"unknown value",
			[]NavigationEntry{{Label: "All", List: "tickets", NavPlacement: NavPlacement{Open: "modal"}}},
			`navigation "All": unknown open "modal"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{
				Lists:      map[string]List{"tickets": {EntityType: "ticket"}},
				Navigation: tc.nav,
			}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected success, got error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error to contain %q, got: %s", tc.wantErr, err.Error())
			}
		})
	}
}

func TestValidateNavigation_Weight(t *testing.T) {
	meta := testMetamodel()
	main := func(e NavigationEntry) NavigationEntry { e.Weight = "main"; return e }
	cases := []struct {
		name    string
		nav     []NavigationEntry
		wantErr string // substring; "" means expect success
	}{
		{"main list", []NavigationEntry{main(NavigationEntry{Label: "All", List: "tickets"})}, ""},
		{"main inside a group", []NavigationEntry{{NavGroup: NavGroup{Group: "Work", Items: []NavigationEntry{
			main(NavigationEntry{Label: "All", List: "tickets"}),
			main(NavigationEntry{Label: "Search", AppPages: AppPages{Search: true}}),
			main(NavigationEntry{Label: "Pile", Pile: "Later"}),
		}}}}, ""},
		{"unknown value", []NavigationEntry{{Label: "All", List: "tickets", NavPlacement: NavPlacement{Weight: "big"}}},
			`navigation "All": unknown weight "big"`},
		{"on a group", []NavigationEntry{{NavGroup: NavGroup{Group: "Work",
			Items: []NavigationEntry{{Label: "All", List: "tickets"}}}, NavPlacement: NavPlacement{Weight: "main"}}},
			`navigation: group "Work" cannot have weight main`},
		{"with flyout", []NavigationEntry{main(NavigationEntry{Label: "Mine", List: "tickets", NavPlacement: NavPlacement{Open: "flyout"}})},
			`navigation "Mine": weight main is not supported with open: flyout`},
		{"on an entities entry", []NavigationEntry{{NavGroup: NavGroup{Group: "G",
			Items: []NavigationEntry{main(NavigationEntry{NavEntities: NavEntities{Entities: "ticket"}})}}}},
			`weight main needs a destination entry`},
		{"same destination twice", []NavigationEntry{
			main(NavigationEntry{Label: "A", List: "tickets"}), main(NavigationEntry{Label: "B", List: "tickets"}),
		}, `navigation "B": another main entry opens the same destination`},
		{"list another entry opens as a flyout", []NavigationEntry{
			{Label: "Mine", List: "tickets", NavPlacement: NavPlacement{Open: "flyout"}}, main(NavigationEntry{Label: "All", List: "tickets"}),
		}, `weight main on list "tickets", which another entry opens as a flyout`},
		{"four mains, counting group items", []NavigationEntry{
			main(NavigationEntry{Label: "A", List: "tickets"}),
			main(NavigationEntry{Label: "S", AppPages: AppPages{Search: true}}),
			{NavGroup: NavGroup{Group: "G", Items: []NavigationEntry{
				main(NavigationEntry{Label: "D", Dashboard: DefaultDashboard}),
				main(NavigationEntry{Label: "P", Pile: "Later"}),
			}}},
		}, "navigation: 4 entries have weight main (at most 3)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Lists: map[string]List{"tickets": {EntityType: "ticket"}}, Navigation: tc.nav}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected success, got error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

// TestValidateNavigation_DocumentInGroup pins that the document check recurses
// into groups like the list/kanban/action checks do.
func TestValidateNavigation_DocumentInGroup(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Documents: map[string]DocumentConfig{"spec": {Script: "docs/spec.lua", EntityType: "ticket"}},
		Navigation: []NavigationEntry{
			{NavGroup: NavGroup{Group: "Reports", Items: []NavigationEntry{
				{Label: "Spec", Document: "spec"},
			}}},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil || !strings.Contains(err.Error(), `document "spec" has entity_type "ticket"`) {
		t.Errorf("expected entity-anchored rejection inside a group, got: %v", err)
	}
}

func TestValidateEntityViews_Valid(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Views: map[string]ViewConfig{
			"ticket_detail": {Entry: ViewEntry{Type: "ticket"}},
		},
		EntityViews: map[string]EntityViewConfig{
			"ticket": {DetailView: "ticket_detail"},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestValidateEntityViews_AbsentIsValid(t *testing.T) {
	// The pre-migration baseline: no entity_views key at all must validate.
	meta := testMetamodel()
	cfg := &Config{}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestValidateEntityViews_UnknownEntityType(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Views: map[string]ViewConfig{
			"any_view": {Entry: ViewEntry{Type: "ticket"}},
		},
		EntityViews: map[string]EntityViewConfig{
			"unknown_type": {DetailView: "any_view"},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil || !strings.Contains(err.Error(), `entity_views: unknown entity type "unknown_type"`) {
		t.Errorf("expected unknown entity type error, got: %v", err)
	}
}

// An entry that declares nothing at all is refused, so an operator does not
// leave a stanza behind that silently does something.
//
// The message widened from "detail_view is empty" when `duplicate:` became a
// second thing an entry may declare (TKT-Z8K2FS): an entry carrying only a
// duplicate block is legitimate, so the refusal is now about the entry being
// entirely empty rather than about detail_view specifically. See
// TestValidateEntityViews_Duplicate for the duplicate-only case.
func TestValidateEntityViews_EmptyEntryIsError(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		EntityViews: map[string]EntityViewConfig{
			"ticket": {DetailView: ""},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil || !strings.Contains(err.Error(), "declares nothing") {
		t.Errorf("expected empty-entry error, got: %v", err)
	}
}

func TestValidateEntityViews_UnknownDetailView(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Views: map[string]ViewConfig{
			"ticket_detail": {Entry: ViewEntry{Type: "ticket"}},
		},
		EntityViews: map[string]EntityViewConfig{
			"ticket": {DetailView: "nonexistent_view"},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil || !strings.Contains(err.Error(), `references unknown view "nonexistent_view"`) {
		t.Errorf("expected unknown view error, got: %v", err)
	}
}

func TestValidateConfig_UnknownTopLevelKey_EntityViewsAccepted(t *testing.T) {
	// Regression: entity_views: must be in validTopLevelKeys.
	meta := testMetamodel()
	yamlData := []byte(`
version: "1.0"
entity_views:
  ticket:
    detail_view: ticket_detail
views:
  ticket_detail:
    entry:
      type: ticket
`)
	cfg := &Config{
		Views: map[string]ViewConfig{
			"ticket_detail": {Entry: ViewEntry{Type: "ticket"}},
		},
		EntityViews: map[string]EntityViewConfig{
			"ticket": {DetailView: "ticket_detail"},
		},
	}
	err := ValidateConfig(yamlData, cfg, meta)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestValidateApp_DefaultWorld pins the LOAD-TIME refusal.
//
// This matters more than an ordinary config typo: an unvalidated
// `default_world` would silently serve the DEFAULT world to every request
// and look exactly like the feature was never configured — no error, no
// warning, just the wrong faces everywhere. Failing the load is the only
// signal an operator gets.
func TestValidateApp_DefaultWorld(t *testing.T) {
	// A schema that declares more than one world must set default_world, or
	// it does not load, so every two-world metamodel here carries the key.
	meta := &metamodel.Metamodel{
		Version: "1.0",
		Worlds: map[string]metamodel.WorldDef{
			"published": {Select: []string{"published"}, Otherwise: "exclude"},
			"site-nl":   {Select: []string{"nl", "en"}, Otherwise: "default"},
		},
		DefaultWorld: "published",
	}
	withSchemaDefault := meta
	oneWorld := &metamodel.Metamodel{Version: "1.0", Worlds: map[string]metamodel.WorldDef{
		"published": {Select: []string{"published"}, Otherwise: "exclude"},
	}}

	tests := []struct {
		name    string
		world   string
		meta    *metamodel.Metamodel
		wantErr string
	}{
		{name: "unset is fine", world: "", meta: meta},
		{name: "one world, no schema key: the alias may name it", world: "published", meta: oneWorld},
		{
			name: "one world, no schema key: the alias may not name another", world: "site-nl", meta: oneWorld,
			wantErr: `world "site-nl" is not declared (declared, in order: published)`,
		},
		{
			// TKT-7IZHP0 D11: beside declared worlds, `default` names nothing.
			name: "the reserved default world is refused beside declared worlds", world: "default", meta: meta,
			wantErr: `world "default" does not exist when worlds are declared`,
		},
		{
			name: "the reserved default world is accepted when none is declared", world: "default",
			meta: &metamodel.Metamodel{Version: "1.0"},
		},
		{
			name:  "a typo is refused, and the error names what IS declared",
			world: "publsihed", meta: meta,
			wantErr: `world "publsihed" is not declared (declared, in order: published, site-nl)`,
		},
		{
			name:  "set with no metamodel is refused rather than assumed valid",
			world: "published", meta: nil,
			wantErr: "no metamodel is available",
		},
		// schema.yaml's default_world is the source; app.default_world is a
		// deprecated alias that must match it (TKT-7IZHP0 D3).
		{name: "alias matching schema default_world accepted", world: "published", meta: withSchemaDefault},
		{name: "alias unset beside schema default_world accepted", world: "", meta: withSchemaDefault},
		{
			name:  "alias contradicting schema default_world refused",
			world: "site-nl", meta: withSchemaDefault,
			wantErr: `"site-nl" contradicts the schema's default world "published"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &Config{App: AppConfig{DefaultWorld: tt.world}}
			errs := validateApp(cfg, tt.meta)
			if tt.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("validateApp(default_world=%q) = %v, want no errors", tt.world, errs)
				}
				return
			}
			if len(errs) == 0 {
				t.Fatalf("validateApp(default_world=%q) = no errors, want %q", tt.world, tt.wantErr)
			}
			if !strings.Contains(errs[0], tt.wantErr) {
				t.Errorf("validateApp(default_world=%q) = %q, want it to contain %q",
					tt.world, errs[0], tt.wantErr)
			}
		})
	}

	t.Run("the refusal lists the declared worlds", func(t *testing.T) {
		// The operator needs to see what they COULD have written; an error that
		// only says "not declared" sends them hunting through schema.yaml.
		cfg := &Config{App: AppConfig{DefaultWorld: "nope"}}
		errs := validateApp(cfg, meta)
		if len(errs) == 0 {
			t.Fatal("expected a refusal")
		}
		for _, w := range []string{"published", "site-nl"} {
			if !strings.Contains(errs[0], w) {
				t.Errorf("error %q does not name the declared world %q", errs[0], w)
			}
		}
	})
}

func TestValidateApp_PlantUMLServerURL(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		wantErr string // substring; "" means valid
	}{
		{name: "empty is valid (disabled)", url: "", wantErr: ""},
		{name: "https is valid", url: "https://plantuml.example.com", wantErr: ""},
		{name: "http is valid", url: "http://localhost:8080", wantErr: ""},
		{name: "https with path is valid", url: "https://example.com/plantuml", wantErr: ""},

		// http is confined to loopback: the SPA puts the diagram source in the
		// URL, so cleartext to anywhere else publishes it on the wire.
		{name: "http to localhost without port is valid", url: "http://localhost", wantErr: ""},
		{name: "http to localhost uppercase is valid", url: "http://LOCALHOST:8080", wantErr: ""},
		{name: "http to 127.0.0.1 is valid", url: "http://127.0.0.1:8080", wantErr: ""},
		{name: "http elsewhere in 127/8 is valid", url: "http://127.1.2.3:8080", wantErr: ""},
		{name: "http to ::1 is valid", url: "http://[::1]:8080", wantErr: ""},
		{name: "https to a remote host stays valid", url: "https://plantuml.internal.example.com", wantErr: ""},
		// Fully-qualified spellings of the same local machine.
		{name: "http to localhost with trailing dot is valid", url: "http://localhost.:8080", wantErr: ""},
		{name: "http to 127.0.0.1 with trailing dot is valid", url: "http://127.0.0.1.:8080", wantErr: ""},
		{name: "http to IPv4-mapped loopback is valid", url: "http://[::ffff:127.0.0.1]:8080", wantErr: ""},
		{name: "http to expanded ::1 is valid", url: "http://[0:0:0:0:0:0:0:1]:8080", wantErr: ""},

		{name: "http to a remote host rejected", url: "http://plantuml.example.com", wantErr: "cleartext"},
		{name: "http to a public IP rejected", url: "http://93.184.216.34", wantErr: "cleartext"},
		// A private range is still a real network segment with other hosts on
		// it, so it gets no exemption.
		{name: "http to an RFC1918 host rejected", url: "http://192.168.1.10:8080", wantErr: "cleartext"},

		// Hosts that only look like loopback. Each of these defeats a naive
		// prefix/suffix/contains check and resolves wherever its owner points it.
		{name: "loopback-prefixed domain rejected", url: "http://localhost.evil.com", wantErr: "cleartext"},
		{name: "loopback-IP-prefixed domain rejected", url: "http://127.0.0.1.evil.com", wantErr: "cleartext"},
		{name: "loopback in userinfo rejected", url: "http://localhost@evil.com", wantErr: "cleartext"},
		{name: "loopback-suffixed domain rejected", url: "http://evil-localhost.com", wantErr: "cleartext"},
		// Stripping one trailing dot must not turn a remote name local.
		{name: "lookalike with trailing dot rejected", url: "http://localhost.evil.com.", wantErr: "cleartext"},
		{name: "double trailing dot rejected", url: "http://localhost..", wantErr: "cleartext"},
		// Unusual encodings of 127.0.0.1 are refused, not decoded (fails safe).
		{name: "decimal-encoded loopback rejected", url: "http://2130706433", wantErr: "cleartext"},
		{name: "unspecified address rejected", url: "http://0.0.0.0:8080", wantErr: "cleartext"},
		{name: "javascript scheme rejected", url: "javascript:alert(1)", wantErr: "scheme must be http or https"},
		{name: "data scheme rejected", url: "data:text/html,x", wantErr: "scheme must be http or https"},
		{name: "protocol-relative rejected", url: "//evil.example", wantErr: "scheme must be http or https"},
		{name: "bare host rejected", url: "evil.example/x", wantErr: "scheme must be http or https"},
		{name: "scheme without host rejected", url: "https://", wantErr: "must include a host"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &Config{App: AppConfig{PlantUMLServerURL: tt.url}}
			// nil metamodel: this table only exercises plantuml_server_url,
			// and the default_world arm short-circuits on an empty value
			// before it would need one.
			errs := validateApp(cfg, nil)
			if tt.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("validateApp(%q) = %v, want no errors", tt.url, errs)
				}
				return
			}
			if len(errs) == 0 {
				t.Fatalf("validateApp(%q) = no errors, want error containing %q", tt.url, tt.wantErr)
			}
			if !strings.Contains(errs[0], tt.wantErr) {
				t.Errorf("validateApp(%q) = %q, want substring %q", tt.url, errs[0], tt.wantErr)
			}
		})
	}
}

func TestCollectConfigWarnings_IncomingRelationFilterWrongSide(t *testing.T) {
	meta := testMetamodel() // belongs-to: from ticket, to category

	tests := []struct {
		name        string
		list        List
		wantWarning bool
	}{
		{
			name: "incoming filter on the `to` side is fine",
			list: List{
				EntityType:     "category",
				FilterControls: []FilterControl{{Relation: "belongs-to", Direction: DirectionIncoming}},
			},
			wantWarning: false,
		},
		{
			name: "incoming filter on the `from` side warns",
			list: List{
				EntityType:     "ticket",
				FilterControls: []FilterControl{{Relation: "belongs-to", Direction: DirectionIncoming}},
			},
			wantWarning: true,
		},
		{
			name: "outgoing filter on the `from` side is fine (no direction check)",
			list: List{
				EntityType:     "ticket",
				FilterControls: []FilterControl{{Relation: "belongs-to"}},
			},
			wantWarning: false,
		},
		{
			name: "property filter control never warns",
			list: List{
				EntityType:     "ticket",
				FilterControls: []FilterControl{{Property: "status"}},
			},
			wantWarning: false,
		},
		{
			name: "incoming filter on a self-referential relation is fine",
			list: List{
				EntityType:     "ticket",
				FilterControls: []FilterControl{{Relation: "blocks", Direction: DirectionIncoming}},
			},
			wantWarning: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &Config{Lists: map[string]List{"lst": tt.list}}
			warnings := CollectConfigWarnings(cfg, meta)
			if tt.wantWarning {
				if len(warnings) == 0 {
					t.Fatalf("expected a warning, got none")
				}
				if !strings.Contains(warnings[0], "belongs-to") ||
					!strings.Contains(warnings[0], "incoming") {

					t.Errorf("warning missing expected detail: %q", warnings[0])
				}
			} else if len(warnings) != 0 {
				t.Errorf("expected no warnings, got %v", warnings)
			}
		})
	}
}

func TestCollectConfigWarnings_NotFatal(t *testing.T) {
	meta := testMetamodel()
	// A wrong-side incoming filter is a warning, NOT a hard validation error.
	cfg := &Config{
		Lists: map[string]List{
			"lst": {
				EntityType:     "ticket",
				FilterControls: []FilterControl{{Relation: "belongs-to", Direction: DirectionIncoming}},
			},
		},
	}
	if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
		t.Fatalf("wrong-side incoming filter should not be a fatal error, got: %v", err)
	}
	if len(CollectConfigWarnings(cfg, meta)) == 0 {
		t.Error("expected a non-fatal warning for the wrong-side incoming filter")
	}
}

// TestCollectConfigWarnings_ConflictingRelationDirections pins RR-9MJRJG: two
// lists of the same entity type configuring the same relation with conflicting
// directions must produce a warning naming the winning (lowest) list ID.
func TestCollectConfigWarnings_ConflictingRelationDirections(t *testing.T) {
	meta := testMetamodel()

	t.Run("conflict warns and names lowest list ID winner", func(t *testing.T) {
		cfg := &Config{Lists: map[string]List{
			"zzz_open": {
				EntityType:     "category",
				FilterControls: []FilterControl{{Relation: "belongs-to", Direction: DirectionIncoming}},
			},
			"aaa_open": {
				EntityType:     "category",
				FilterControls: []FilterControl{{Relation: "belongs-to", Direction: DirectionOutgoing}},
			},
		}}
		warnings := CollectConfigWarnings(cfg, meta)
		found := false
		for _, w := range warnings {
			if strings.Contains(w, "conflicting directions") && strings.Contains(w, `"aaa_open"`) {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected a conflicting-directions warning naming aaa_open, got %v", warnings)
		}
	})

	t.Run("agreeing directions across lists do not warn", func(t *testing.T) {
		cfg := &Config{Lists: map[string]List{
			"a": {EntityType: "ticket", FilterControls: []FilterControl{{Relation: "belongs-to"}}},
			"b": {EntityType: "ticket", FilterControls: []FilterControl{{Relation: "belongs-to", Direction: DirectionOutgoing}}},
		}}
		for _, w := range CollectConfigWarnings(cfg, meta) {
			if strings.Contains(w, "conflicting directions") {
				t.Errorf("unexpected conflict warning: %q", w)
			}
		}
	})

	// A board's controls take part in the resolution (BUG-GEMNW6), so a board
	// disagreeing with a list is ignored at runtime and must be reported; the
	// list wins.
	t.Run("a kanban conflicting with a list warns and the list wins", func(t *testing.T) {
		cfg := &Config{
			Lists: map[string]List{
				"categories": {
					EntityType:     "category",
					FilterControls: []FilterControl{{Relation: "belongs-to", Direction: DirectionIncoming}},
				},
			},
			Kanbans: map[string]Kanban{
				"board": {
					EntityType:     "category",
					FilterControls: []FilterControl{{Relation: "belongs-to", Direction: DirectionOutgoing}},
				},
			},
		}
		found := false
		for _, w := range CollectConfigWarnings(cfg, meta) {
			if strings.Contains(w, "conflicting directions") &&
				strings.Contains(w, `list "categories"`) && strings.Contains(w, "kanban board=outgoing") {

				found = true
			}
		}
		if !found {
			t.Fatalf("expected a conflict warning with list categories winning over kanban board, got %v",
				CollectConfigWarnings(cfg, meta))
		}
	})
}

// TestCollectConfigWarnings_RelationPropertyNameCollision pins RR-0HWAS0: a
// relation FilterControl whose name also names a property of the list's entity
// type (disjoint namespaces) is flagged, because the runtime routes the filter
// to the property.
func TestCollectConfigWarnings_RelationPropertyNameCollision(t *testing.T) {
	// taak has property "belongs_to"; the metamodel also has a global relation
	// "belongs_to". Configuring a relation filter on it collides.
	meta := &metamodel.Metamodel{
		Version: "1.0",
		Entities: map[string]metamodel.EntityDef{
			"taak": {
				Label:    "Taak",
				IDPrefix: "TAAK-",
				Properties: map[string]metamodel.PropertyDef{
					"title":      {Type: "string", Required: true},
					"belongs_to": {Type: "string"},
				},
			},
			"project": {Label: "Project", IDPrefix: "PRJ-", Properties: map[string]metamodel.PropertyDef{"name": {Type: "string"}}},
		},
		Relations: map[string]metamodel.RelationDef{
			"belongs_to": {Label: "belongs to", From: []string{"taak"}, To: []string{"project"}},
		},
	}

	t.Run("relation control colliding with a property warns", func(t *testing.T) {
		cfg := &Config{Lists: map[string]List{
			"taken": {EntityType: "taak", FilterControls: []FilterControl{{Relation: "belongs_to"}}},
		}}
		warnings := CollectConfigWarnings(cfg, meta)
		found := false
		for _, w := range warnings {
			if strings.Contains(w, "collides with a property") && strings.Contains(w, "belongs_to") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected a name-collision warning, got %v", warnings)
		}
	})

	t.Run("explicit property control disambiguates, no warning", func(t *testing.T) {
		cfg := &Config{Lists: map[string]List{
			"taken": {EntityType: "taak", FilterControls: []FilterControl{
				{Property: "belongs_to"},
				{Relation: "belongs_to"},
			}},
		}}
		for _, w := range CollectConfigWarnings(cfg, meta) {
			if strings.Contains(w, "collides with a property") {
				t.Errorf("unexpected collision warning when a property control disambiguates: %q", w)
			}
		}
	})
}

// TestViewCommandPermissionWarning pins that a `permission:` on a view command
// is surfaced as a warning. The key is inert there (TKT-MJ02AO), and silently
// ignoring it would let an author believe they had granted access.
func TestViewCommandPermissionWarning(t *testing.T) {
	meta := &metamodel.Metamodel{}

	t.Run("view command with permission warns", func(t *testing.T) {
		cfg := &Config{Commands: map[string]CommandConfig{
			"v": {Label: "V", Script: "echo hi", Context: "view", Permission: "command:v"},
		}}
		warnings := CollectConfigWarnings(cfg, meta)
		var found bool
		for _, w := range warnings {
			if strings.Contains(w, `command "v"`) && strings.Contains(w, "ignored for context: view") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected a view-permission warning, got %v", warnings)
		}
	})

	t.Run("view command without permission is silent", func(t *testing.T) {
		cfg := &Config{Commands: map[string]CommandConfig{
			"v": {Label: "V", Script: "echo hi", Context: "view"},
		}}
		for _, w := range CollectConfigWarnings(cfg, meta) {
			if strings.Contains(w, "ignored for context: view") {
				t.Errorf("unexpected warning: %s", w)
			}
		}
	})

	t.Run("non-view command with permission is silent", func(t *testing.T) {
		cfg := &Config{Commands: map[string]CommandConfig{
			"g": {Label: "G", Script: "echo hi", Context: "global", Permission: "command:g"},
		}}
		for _, w := range CollectConfigWarnings(cfg, meta) {
			if strings.Contains(w, "ignored for context: view") {
				t.Errorf("unexpected warning: %s", w)
			}
		}
	})
}

// TestValidateDocuments_LegacyIDPlaceholderRejected pins that a config written
// against the removed {id}/{id_lower} placeholders fails at load with the
// replacement named, rather than silently passing the literal through
// (TKT-QGHNVA).
func TestValidateDocuments_LegacyIDPlaceholderRejected(t *testing.T) {
	meta := testMetamodel()

	for _, arg := range []string{"{id}", "{id_lower}", "--entry={id}"} {
		cfg := &Config{
			Documents: map[string]DocumentConfig{
				"release_notes": {EntityType: "ticket", Command: []string{"my-renderer", arg}},
			},
		}
		err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
		if err == nil {
			t.Fatalf("arg %q: expected an error, got nil", arg)
		}
		if !strings.Contains(err.Error(), "{in}") {
			t.Errorf("arg %q: error should name {in} as the replacement, got: %s", arg, err.Error())
		}
	}
}

// TestValidateConfig_FormRelationSelfReferencing_RequiresDirection pins the one
// case inference cannot resolve: when the form's entity type is BOTH the from
// and the to of the relation, outgoing and incoming are equally valid and mean
// opposite things. Guessing would silently pick one reading, so the author must
// say which.
func TestValidateConfig_FormRelationSelfReferencing_RequiresDirection(t *testing.T) {
	meta := inverseTestMetamodel(t)
	cfg := &Config{
		Forms: map[string]Form{
			"edit_from": {
				EntityType: "from_entity",
				Relations:  []FormRelation{{Relation: "depends_on"}},
			},
		},
	}

	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil {
		t.Fatal("expected an error for a self-referencing relation with no explicit direction")
	}
	msg := err.Error()
	for _, want := range []string{"depends_on", "from_entity", "direction"} {
		if !strings.Contains(msg, want) {
			t.Errorf("expected error to mention %q, got: %v", want, err)
		}
	}
}

// An explicit direction resolves the ambiguity either way.
func TestValidateConfig_FormRelationSelfReferencing_ExplicitDirectionOK(t *testing.T) {
	meta := inverseTestMetamodel(t)
	for _, dir := range []Direction{DirectionOutgoing, DirectionIncoming} {
		t.Run(string(dir), func(t *testing.T) {
			cfg := &Config{
				Forms: map[string]Form{
					"edit_from": {
						EntityType: "from_entity",
						Relations:  []FormRelation{{Relation: "depends_on", Direction: dir}},
					},
				},
			}
			if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
				t.Errorf("explicit direction %q should validate, got: %v", dir, err)
			}
		})
	}
}

// TestValidateConfig_EmptyDirectionStringIsNotOutgoing pins the fix for a hole
// in the ambiguity check: `direction: ""` (written but empty, as a templating
// system or config generator emits) used to unmarshal to "outgoing" and so
// walked straight past the self-referencing check that is the whole point of
// requiring an explicit direction. An empty value must be treated the same as
// an absent key — inferred, and rejected when ambiguous.
func TestValidateConfig_EmptyDirectionStringIsNotOutgoing(t *testing.T) {
	meta := inverseTestMetamodel(t)

	t.Run("ambiguous relation still errors", func(t *testing.T) {
		cfg := &Config{
			Forms: map[string]Form{
				"edit_from": {
					EntityType: "from_entity",
					Relations:  []FormRelation{{Relation: "depends_on", Direction: ""}},
				},
			},
		}
		if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err == nil {
			t.Fatal("empty direction must not bypass the self-referencing check")
		}
	})

	t.Run("to-side binding still infers incoming", func(t *testing.T) {
		cfg := &Config{
			Forms: map[string]Form{
				"edit_to": {
					EntityType: "to_entity",
					Relations:  []FormRelation{{Relation: "connects_to", Direction: ""}},
				},
			},
		}
		if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
			t.Fatalf("empty direction should infer incoming on a to-side binding, got: %v", err)
		}
	})
}

// TestValidateConfig_AmbiguousDirection_AllSurfaces pins that every surface
// carrying a `direction:` refuses to guess on a self-referencing relation, not
// just form relations. A wrong side is a silent bug on each of them: a list
// column or kanban card renders the wrong neighbors, a filter control filters
// the wrong edge, and a CalDAV collection selects the wrong members.
func TestValidateConfig_AmbiguousDirection_AllSurfaces(t *testing.T) {
	meta := inverseTestMetamodel(t)
	// from_entity is BOTH the from and the to of depends_on.
	const selfRef = "depends_on"

	tests := []struct {
		name string
		cfg  *Config
	}{
		{
			name: "list column",
			cfg: &Config{Lists: map[string]List{
				"l": {EntityType: "from_entity", Columns: []ListColumn{{Relation: selfRef}}},
			}},
		},
		{
			name: "list filter control",
			cfg: &Config{Lists: map[string]List{
				"l": {EntityType: "from_entity", FilterControls: []FilterControl{{Relation: selfRef}}},
			}},
		},
		{
			name: "kanban card field",
			cfg: &Config{Kanbans: map[string]Kanban{
				"k": {
					EntityType:     "from_entity",
					ColumnProperty: "status",
					Card:           KanbanCard{Fields: []KanbanCardField{{Relation: selfRef}}},
				},
			}},
		},
		{
			name: "kanban filter control",
			cfg: &Config{Kanbans: map[string]Kanban{
				"k": {
					EntityType:     "from_entity",
					ColumnProperty: "status",
					FilterControls: []FilterControl{{Relation: selfRef}},
				},
			}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateConfig([]byte(`version: "1.0"`), tt.cfg, meta)
			if err == nil {
				t.Fatalf("%s: expected an ambiguity error for a self-referencing relation", tt.name)
			}
			msg := err.Error()
			for _, want := range []string{selfRef, "from_entity", "direction"} {
				if !strings.Contains(msg, want) {
					t.Errorf("expected error to mention %q, got: %v", want, err)
				}
			}
		})
	}
}

// An unambiguous binding on those same surfaces must stay silent — inference
// resolves it, so requiring the key would be noise.
func TestValidateConfig_UnambiguousDirection_AllSurfaces(t *testing.T) {
	meta := inverseTestMetamodel(t)
	// to_entity is only ever the TO of connects_to.
	cfg := &Config{
		Lists: map[string]List{
			"l": {
				EntityType:     "to_entity",
				Columns:        []ListColumn{{Relation: "connects_to"}},
				FilterControls: []FilterControl{{Relation: "connects_to"}},
			},
		},
		Kanbans: map[string]Kanban{
			"k": {
				EntityType:     "to_entity",
				ColumnProperty: "status",
				Card:           KanbanCard{Fields: []KanbanCardField{{Relation: "connects_to"}}},
				FilterControls: []FilterControl{{Relation: "connects_to"}},
			},
		},
	}
	if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
		t.Fatalf("unambiguous bindings should validate without an explicit direction, got: %v", err)
	}
}

// TestValidateLists_CreateWorld pins the load-time refusal of a mistyped
// `create_world`.
//
// A typo silently opens the create form in the LIST's own world — precisely
// the behavior the key exists to override, and indistinguishable from never
// having set it. Same failure shape as app.default_world above.
//
// What is deliberately NOT validated: whether the target world resolves a face
// for this type. Linking to another world always works, and a create writes
// the DEFAULT face regardless — it names no face, and no world reaches a
// write — so there is no combination to reject. The real gate is ACL, which is
// per-principal and therefore not a load-time question.
func TestValidateLists_CreateWorld(t *testing.T) {
	meta := &metamodel.Metamodel{
		Version: "1.0",
		Entities: map[string]metamodel.EntityDef{
			"policy": {
				Properties: map[string]metamodel.PropertyDef{"title": {Type: "string"}},
			},
		},
		Worlds: map[string]metamodel.WorldDef{
			"published": {Select: []string{"published"}, Otherwise: "exclude"},
			"editorial": {Select: []string{"draft"}, Otherwise: "default"},
		},
		DefaultWorld: "editorial",
	}

	tests := []struct {
		name        string
		createWorld string
		wantErr     string
	}{
		{name: "unset is fine — the form opens in the list's own world"},
		{name: "a declared world is accepted", createWorld: "editorial"},
		{
			// TKT-7IZHP0 D11: beside declared worlds, `default` names nothing.
			name: "the reserved default world is refused", createWorld: "default",
			wantErr: `create_world: world "default" does not exist when worlds are declared`,
		},
		{
			name:        "a typo is refused, and the error names what IS declared",
			createWorld: "editorail",
			wantErr:     `create_world: world "editorail" is not declared`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &Config{Lists: map[string]List{
				"policies": {
					EntityType: "policy",
					Title:      "Policies",
					ListForms:  ListForms{CreateForm: "new_policy"},
					ListTypes:  ListTypes{CreateWorld: tt.createWorld},
					Columns:    []ListColumn{{Property: "title"}},
				},
			}}
			errs := validateLists(cfg, meta)
			if tt.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("validateLists(create_world=%q) = %v, want no errors", tt.createWorld, errs)
				}
				return
			}
			if len(errs) == 0 {
				t.Fatalf("validateLists(create_world=%q) = no errors, want %q", tt.createWorld, tt.wantErr)
			}
			joined := strings.Join(errs, "\n")
			if !strings.Contains(joined, tt.wantErr) {
				t.Errorf("validateLists(create_world=%q) = %q, want it to contain %q",
					tt.createWorld, joined, tt.wantErr)
			}
		})
	}
}

// A kanban `condition:` loads like a list's, and one that does not compile
// fails at load the same way.
func TestValidateConfig_KanbanCondition(t *testing.T) {
	_, err := loadAndValidate(t, `
version: "1.0"
kanbans:
  today:
    entity_type: ticket
    column_property: status
    condition: "entity.status ~= 'closed'"
    card: {title: title}
`)
	if err != nil {
		t.Fatalf("a kanban condition should load: %v", err)
	}
}

// The same condition on a LIST is accepted.
func TestValidateConfig_ListConditionAccepted(t *testing.T) {
	mm := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"taak": {Properties: map[string]metamodel.PropertyDef{
				"status": {Type: metamodel.PropertyTypeString},
				"titel":  {Type: metamodel.PropertyTypeString},
			}},
		},
	}
	src := []byte(`
lists:
  open:
    entity_type: taak
    condition: "entity.status ~= 'gereed'"
    columns:
      - property: titel
`)
	var cfg Config
	if err := yaml.Unmarshal(src, &cfg); err != nil {
		t.Fatal(err)
	}
	if err := ValidateConfig(src, &cfg, mm); err != nil {
		t.Fatalf("a list condition must be accepted: %v", err)
	}
}

// TestValidateConfig_NestedSection sweeps the `display: nested` checks. Each
// case builds a two-step traverse (entry → blocked → deeper) and varies only
// the section, so a failure points at the rule under test rather than at the
// fixture.
func TestValidateConfig_NestedSection(t *testing.T) {
	twoStep := []ViewTraverse{
		{From: "entry", Follow: "blocks", CollectAs: "blocked"},
		{From: "blocked", Follow: "blocks", CollectAs: "deeper"},
	}

	tests := []struct {
		name     string
		traverse []ViewTraverse
		section  ViewSection
		wantErr  string // substring; empty means the config must validate
	}{
		{
			name:     "valid two-level nesting",
			traverse: twoStep,
			section:  ViewSection{Source: "blocked", Display: "nested", Children: "deeper"},
		},
		{
			name:     "children omitted",
			traverse: twoStep,
			section:  ViewSection{Source: "blocked", Display: "nested"},
			wantErr:  "no children",
		},
		{
			name:     "children names an unknown collection",
			traverse: twoStep,
			section:  ViewSection{Source: "blocked", Display: "nested", Children: "nope"},
			wantErr:  `unknown collection "nope" in children`,
		},
		{
			name:     "children equals source",
			traverse: twoStep,
			section:  ViewSection{Source: "blocked", Display: "nested", Children: "blocked"},
			wantErr:  "under itself",
		},
		{
			// The child rule walks from `entry`, so its results are siblings of
			// the section's rows, not their children. Renders an empty tree.
			name: "children rule does not traverse from source",
			traverse: []ViewTraverse{
				{From: "entry", Follow: "blocks", CollectAs: "blocked"},
				{From: "entry", Follow: "belongs-to", CollectAs: "cats"},
			},
			section: ViewSection{Source: "blocked", Display: "nested", Children: "cats"},
			wantErr: "must start from the section's source",
		},
		{
			// The recursive walk reports ids level by level without retaining
			// which node each came from, so the tree would render flat.
			name: "children collected recursively",
			traverse: []ViewTraverse{
				{From: "entry", Follow: "blocks", CollectAs: "blocked"},
				{From: "blocked", Follow: "blocks", CollectAs: "deeper", Recursive: true},
			},
			section: ViewSection{Source: "blocked", Display: "nested", Children: "deeper"},
			wantErr: "collected recursively",
		},
		{
			name:     "children set on a non-nested display",
			traverse: twoStep,
			section:  ViewSection{Source: "blocked", Display: "list", Children: "deeper"},
			wantErr:  "requires display: nested",
		},
		{
			name:     "columns: refused on a nested section",
			traverse: twoStep,
			section: ViewSection{
				Source: "blocked", Display: DisplayNested, Children: "deeper",
				Columns: []ListColumn{{Property: "title"}},
			},
			wantErr: "takes parent_columns/child_columns",
		},
		{
			// The point of splitting by level: `blocks` is ticket→ticket, so
			// both levels are the SAME type, and only a per-level key can give
			// them different columns.
			name:     "same type at both levels takes different columns",
			traverse: twoStep,
			section: ViewSection{
				Source: "blocked", Display: DisplayNested, Children: "deeper",
				ParentColumns: map[string][]ListColumn{"ticket": {{Property: "status"}}},
				ChildColumns:  map[string][]ListColumn{"ticket": {{Property: "title"}}},
			},
		},
		{
			name:     "child column property absent from its declared type",
			traverse: twoStep,
			section: ViewSection{
				Source: "blocked", Display: DisplayNested, Children: "deeper",
				ChildColumns: map[string][]ListColumn{"ticket": {{Property: "nonesuch"}}},
			},
			wantErr: `property "nonesuch" not in entity "ticket"`,
		},
		{
			name:     "columns declared for a type the level never holds",
			traverse: twoStep,
			section: ViewSection{
				Source: "blocked", Display: DisplayNested, Children: "deeper",
				ChildColumns: map[string][]ListColumn{"category": {{Property: "name"}}},
			},
			wantErr: "which this level never holds",
		},
		{
			// A heterogeneous relation: each reachable type names its own
			// columns, including one the OTHER type does not have.
			name: "heterogeneous children, per-type columns",
			traverse: []ViewTraverse{
				{From: "entry", Follow: "blocks", CollectAs: "blocked"},
				{From: "blocked", Follow: "relates-to", CollectAs: "things"},
			},
			section: ViewSection{
				Source: "blocked", Display: DisplayNested, Children: "things",
				ChildColumns: map[string][]ListColumn{
					"ticket":   {{Property: "status"}},
					"category": {{Property: "name"}},
				},
			},
		},
		{
			name:     "parent_columns on a non-nested display",
			traverse: twoStep,
			section: ViewSection{
				Source: "blocked", Display: "list",
				ParentColumns: map[string][]ListColumn{"ticket": {{Property: "status"}}},
			},
			wantErr: "sets parent_columns but display is",
		},
		// Sort keys are per level, so using the wrong key for the display is
		// refused rather than silently ignored (TKT-9OFGH4).
		{
			name:     "parent_sort and child_sort on a nested display",
			traverse: twoStep,
			section: ViewSection{
				Source: "blocked", Display: DisplayNested, Children: "deeper",
				ParentSort: []SortSpec{{Property: "status"}},
				ChildSort:  []SortSpec{{Property: "status", Direction: "desc"}},
			},
		},
		{
			name:     "sort on a flat display",
			traverse: twoStep,
			section:  ViewSection{Source: "blocked", Display: "table", Sort: []SortSpec{{Property: "status"}}},
		},
		{
			name:     "sort on a nested display",
			traverse: twoStep,
			section: ViewSection{
				Source: "blocked", Display: DisplayNested, Children: "deeper",
				Sort: []SortSpec{{Property: "status"}},
			},
			wantErr: "takes parent_sort/child_sort",
		},
		{
			name:     "child_sort on a flat display",
			traverse: twoStep,
			section: ViewSection{
				Source: "blocked", Display: "list",
				ChildSort: []SortSpec{{Property: "status"}},
			},
			wantErr: "sets child_sort but display is",
		},
		{
			name:     "sort on an undeclared property",
			traverse: twoStep,
			section: ViewSection{
				Source: "blocked", Display: "list",
				Sort: []SortSpec{{Property: "nope"}},
			},
			wantErr: "which no type at this level declares",
		},
		{
			name:     "sort on id is always valid",
			traverse: twoStep,
			section:  ViewSection{Source: "blocked", Display: "list", Sort: []SortSpec{{Property: "id"}}},
		},
		{
			name:     "sort on modified is refused",
			traverse: twoStep,
			section:  ViewSection{Source: "blocked", Display: "list", Sort: []SortSpec{{Property: "modified"}}},
			wantErr:  "which a section cannot order by",
		},
		{
			name:     "sort with an invalid direction",
			traverse: twoStep,
			section: ViewSection{
				Source: "blocked", Display: "list",
				Sort: []SortSpec{{Property: "status", Direction: "sideways"}},
			},
			wantErr: "invalid direction",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Views: map[string]ViewConfig{
				"test": {
					Entry:    ViewEntry{Type: "ticket"},
					Traverse: tc.traverse,
					Sections: []ViewSection{tc.section},
				},
			}}

			err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel())
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected valid config, got: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

// TestValidateConfig_NestedSectionRefusedInSidePanel pins that `display: nested`
// cannot be authored in a form's side panel.
//
// A side panel reuses ViewSection and renders through the same buildSections
// path, so the tree would be BUILT — but v1.SidePanelSection has no field to
// carry it, so it is dropped on the wire and the operator gets a heading with
// nothing under it. Refusing at load is the honest answer (RR-MGMHAC).
func TestValidateConfig_NestedSectionRefusedInSidePanel(t *testing.T) {
	cfg := &Config{
		Forms: map[string]Form{
			"ticket_form": {
				EntityType: "ticket",
				Fields:     []FormField{{Property: "title"}},
				SidePanel: &SidePanelConfig{
					Sections: []ViewSection{
						{Heading: "Children", Source: "entry", Display: DisplayNested, Children: "kids"},
					},
				},
			},
		},
	}

	err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel())
	if err == nil {
		t.Fatal("expected display: nested in a side panel to be rejected")
	}
	if !strings.Contains(err.Error(), "side_panel") ||
		!strings.Contains(err.Error(), "cannot render") {

		t.Errorf("error should name the side panel and say it cannot render, got: %v", err)
	}
}

// TKT-7YHKD1: keep_on_add_another carries a field's value across a
// "Create & add another" reset. The key must survive the round trip on BOTH
// FormField and FormRelation — a missing struct tag would make yaml.v3 drop it
// in silence (the FormRelation.Span failure mode), leaving the validator happy
// and the SPA blind.
func TestValidateConfig_KeepOnAddAnotherRoundTrips(t *testing.T) {
	src := []byte(`version: "1.0"
forms:
  new-ticket:
    entity_type: ticket
    fields:
      - property: title
      - property: assignee
        keep_on_add_another: true
    relations:
      - relation: belongs-to
        keep_on_add_another: true
`)
	var cfg Config
	if err := yaml.Unmarshal(src, &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if err := ValidateConfig(src, &cfg, testMetamodel()); err != nil {
		t.Fatalf("expected valid config, got: %v", err)
	}

	form := cfg.Forms["new-ticket"]
	if form.Fields[0].KeepOnAddAnother {
		t.Error("field without the key should be false")
	}
	// Asserting true (not merely "no error") is the point: an absent struct
	// tag makes an absence-assertion pass vacuously.
	if !form.Fields[1].KeepOnAddAnother {
		t.Error("field keep_on_add_another should decode as true")
	}
	if !form.Relations[0].KeepOnAddAnother {
		t.Error("relation keep_on_add_another should decode as true")
	}
}

// A hidden field never renders and is excluded from the editable property set,
// so it has no user-entered value for the reset to carry — the key is inert
// there and that is worth telling the author about.
func TestValidateConfig_KeepOnAddAnotherRejectedOnHiddenField(t *testing.T) {
	cfg := &Config{
		Forms: map[string]Form{
			"test": {
				EntityType: "ticket",
				Fields: []FormField{{
					Property:         "assignee",
					Hidden:           true,
					KeepOnAddAnother: true,
				}},
			},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel())
	if err == nil {
		t.Fatal("expected error for keep_on_add_another on a hidden field")
	}
	if !strings.Contains(err.Error(), "keep_on_add_another on a hidden field") {
		t.Errorf("expected inert-key error, got: %v", err)
	}
}

// The mode:edit form is deliberately NOT rejected. Mode has no Go consumer and
// getEditFormId falls back to any form for the type, so such a form is still
// reachable as a create form — rejecting here would refuse a working config.
func TestValidateConfig_KeepOnAddAnotherAllowedOnEditModeForm(t *testing.T) {
	cfg := &Config{
		Forms: map[string]Form{
			"test": {
				EntityType: "ticket",
				Mode:       "edit",
				Fields: []FormField{{
					Property:         "assignee",
					KeepOnAddAnother: true,
				}},
			},
		},
	}
	if err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel()); err != nil {
		t.Errorf("keep_on_add_another on a mode:edit form should be allowed, got: %v", err)
	}
}

// TestValidateDocuments_ReservedExportNameRejected pins the config half of the
// document-export routing premise. `/_documents/{doc}/_export` is the export
// route, so a document literally named "_export" would be unreachable — every
// request for it would route to the export handler instead. The other half (an
// entity id can never be "_export") is guaranteed by entity.ValidateID; this
// rule closes the side that config controls.
func TestValidateDocuments_ReservedExportNameRejected(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Documents: map[string]DocumentConfig{
			ReservedExportSegment: {EntityType: "ticket", Script: "docs/r.lua"},
		},
	}

	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil {
		t.Fatal("expected a document named \"_export\" to be rejected at load")
	}
	if !strings.Contains(err.Error(), ReservedExportSegment) {
		t.Errorf("error should name the reserved segment, got: %s", err.Error())
	}
}

// capabilities.tokens is refused on a document at load: a render is a GET,
// and a token refresh would spend a rotated refresh token (TKT-01KZSO).
// Actions may still hold it.
func TestValidateDocuments_TokensRefused(t *testing.T) {
	meta := testMetamodel()
	cfg := &Config{
		Documents: map[string]DocumentConfig{
			"report": {EntityType: "ticket", Script: "docs/r.lua",
				Capabilities: metamodel.Capabilities{HTTP: true, Tokens: []string{"basecamp"}}},
		},
	}
	err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
	if err == nil {
		t.Fatal("a document with capabilities.tokens was accepted")
	}
	if !strings.Contains(err.Error(), `document "report": capabilities.tokens is not supported`) {
		t.Errorf("error should name the document and the key, got: %s", err)
	}

	cfg.Documents["report"] = DocumentConfig{EntityType: "ticket", Script: "docs/r.lua",
		Capabilities: metamodel.Capabilities{HTTP: true}}
	if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
		t.Errorf("a document without tokens should load, got: %v", err)
	}
}

// A document whose name merely CONTAINS the reserved segment is fine — only the
// exact name collides with the route.
func TestValidateDocuments_NameContainingExportAllowed(t *testing.T) {
	meta := testMetamodel()
	for _, name := range []string{"_exports", "export", "sales_export"} {
		t.Run(name, func(t *testing.T) {
			cfg := &Config{
				Documents: map[string]DocumentConfig{
					name: {EntityType: "ticket", Script: "docs/r.lua"},
				},
			}
			if err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta); err != nil {
				t.Errorf("document %q should be allowed, got: %v", name, err)
			}
		})
	}
}

func TestValidateNavigation_Status(t *testing.T) {
	meta := testMetamodel()
	rule := func(tone, label string) NavStatusRule { return NavStatusRule{Tone: tone, Label: label} }

	cases := []struct {
		name    string
		nav     []NavigationEntry
		wantErr string // substring; "" means expect success
	}{
		{"on a list", []NavigationEntry{{Label: "Mine", List: "tickets",
			Status: []NavStatusRule{rule("error", "{count} late"), rule("new", "{count} open")}}}, ""},
		{
			"inside a group",
			[]NavigationEntry{{NavGroup: NavGroup{Group: "Work", Items: []NavigationEntry{
				{Label: "Mine", List: "tickets", Status: []NavStatusRule{rule("warning", "{count} soon")}},
			}}}},
			"",
		},
		{
			"on a non-list entry",
			[]NavigationEntry{{Label: "Settings", AppPages: AppPages{Settings: true}, Status: []NavStatusRule{rule("info", "x")}}},
			`navigation "Settings": status is only supported on a list or page entry`,
		},
		{
			"unknown tone",
			[]NavigationEntry{{Label: "Mine", List: "tickets", Status: []NavStatusRule{rule("danger", "x")}}},
			`navigation "Mine": status[0]: unknown tone "danger"`,
		},
		{
			"missing label",
			[]NavigationEntry{{Label: "Mine", List: "tickets", Status: []NavStatusRule{rule("error", " ")}}},
			`navigation "Mine": status[0]: label is required`,
		},
		{
			"too many rules",
			[]NavigationEntry{{Label: "Mine", List: "tickets", Status: []NavStatusRule{
				rule("error", "a"), rule("warning", "b"), rule("info", "c"), rule("new", "d"),
			}}},
			`navigation "Mine": status has 4 rules (at most 3)`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{
				Lists:      map[string]List{"tickets": {EntityType: "ticket"}},
				Navigation: tc.nav,
			}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("expected success, got error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestNavStatusEntries_KeysFollowTheTree(t *testing.T) {
	status := []NavStatusRule{{Tone: "new", Label: "x"}}
	cfg := &Config{Navigation: []NavigationEntry{
		{Label: "Home", Dashboard: DefaultDashboard},
		{Label: "Top", List: "a", Status: status},
		{NavGroup: NavGroup{Group: "Work", Items: []NavigationEntry{
			{Label: "Plain", List: "b"},
			{Label: "Mine", List: "c", Status: status},
		}}},
	}}

	got := NavStatusEntries(cfg)
	var keys []string
	for _, e := range got {
		keys = append(keys, e.Key+"="+e.Entry.Label)
	}
	want := []string{"1=Top", "2.1=Mine"}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Errorf("keys = %v, want %v", keys, want)
	}
	if id := NavStatusConditionID("2.1", 0); id != "2.1#0" {
		t.Errorf("condition id = %q", id)
	}
}

func TestValidateConfig_ListFaceColumn(t *testing.T) {
	tests := []struct {
		name    string
		faces   map[string]metamodel.FaceDef
		column  ListColumn
		wantErr string
	}{
		{
			name:   "faced type accepts a face column",
			faces:  map[string]metamodel.FaceDef{"concept": {}, "vastgesteld": {}},
			column: ListColumn{Face: true, Label: "Status"},
		},
		{
			name:    "type without faces refuses it",
			column:  ListColumn{Face: true},
			wantErr: `column[0] is a face column, but entity "ticket" declares no faces`,
		},
		{
			name:    "face with a property is refused",
			faces:   map[string]metamodel.FaceDef{"concept": {}},
			column:  ListColumn{Face: true, Property: "title"},
			wantErr: "column[0] sets face together with property or relation",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			meta := testMetamodel()
			ticket := meta.Entities["ticket"]
			ticket.Faces = tc.faces
			meta.Entities["ticket"] = ticket
			cfg := &Config{Lists: map[string]List{
				"test": {EntityType: "ticket", Columns: []ListColumn{tc.column}},
			}}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, meta)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("want error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

// TestValidateKanbans_CardFieldCounts pins the load-time rules for the two
// count shapes of a card field (TKT-WA25G2).
func TestValidateKanbans_CardFieldCounts(t *testing.T) {
	commentable := testMetamodel()
	commentable.Comments = &metamodel.CommentsConfig{Enabled: true, On: []string{"ticket"}}

	tests := []struct {
		name    string
		field   KanbanCardField
		meta    *metamodel.Metamodel
		wantErr string // substring; "" means valid
	}{
		{"relation count", KanbanCardField{Relation: "belongs-to", Display: "count"}, commentable, ""},
		{"comments", KanbanCardField{Comments: true, Label: "Notes"}, commentable, ""},
		{"display without relation", KanbanCardField{Property: "status", Display: "count"}, commentable,
			"display: count needs a relation"},
		{"unknown display", KanbanCardField{Relation: "belongs-to", Display: "titles"}, commentable,
			`display "titles" is not supported`},
		{"comments with property", KanbanCardField{Comments: true, Property: "status"}, commentable,
			"comments cannot be combined"},
		{"comments with relation", KanbanCardField{Comments: true, Relation: "blocks"}, commentable,
			"comments cannot be combined"},
		{"comments on a type without commenting", KanbanCardField{Comments: true}, testMetamodel(),
			`comments are not enabled for entity type "ticket"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &Config{Kanbans: map[string]Kanban{"k": {
				EntityType:     "ticket",
				ColumnProperty: "status",
				Card:           KanbanCard{Fields: []KanbanCardField{tt.field}},
			}}}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, tt.meta)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected valid, got: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", tt.wantErr, err)
			}
		})
	}
}

// TestValidateKanbanBusyField pins the load-time rules for a busy card
// field that need no realtime.yaml (TKT-21G6JS): it stands alone, a card
// has at most one, and it is labeled by its channel type.
func TestValidateKanbanBusyField(t *testing.T) {
	tests := []struct {
		name    string
		fields  []KanbanCardField
		wantErr string // substring; "" means valid
	}{
		{"alone", []KanbanCardField{{Property: "title"}, {Busy: "run"}}, ""},
		{"with label off", []KanbanCardField{{Busy: "run", ShowLabel: new(false)}}, ""},
		{"with property", []KanbanCardField{{Busy: "run", Property: "status"}}, "busy cannot be combined"},
		{"with relation", []KanbanCardField{{Busy: "run", Relation: "blocks"}}, "busy cannot be combined"},
		{"with comments", []KanbanCardField{{Busy: "run", Comments: true}}, "busy cannot be combined"},
		{"with display", []KanbanCardField{{Busy: "run", Display: "count"}}, "busy cannot be combined"},
		{"twice", []KanbanCardField{{Busy: "run"}, {Busy: "review"}},
			`kanban "k": card.fields[1]: a card has at most one busy field`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &Config{Kanbans: map[string]Kanban{"k": {
				EntityType:     "ticket",
				ColumnProperty: "status",
				Card:           KanbanCard{Fields: tt.fields},
			}}}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel())
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected valid, got: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", tt.wantErr, err)
			}
		})
	}
	if got := (KanbanCardField{Busy: "run"}).DisplayLabel(); got != "run" {
		t.Errorf("DisplayLabel = %q, want the channel type", got)
	}
	if got := (KanbanCardField{Busy: "run", Label: "Agent"}).DisplayLabel(); got != "Agent" {
		t.Errorf("DisplayLabel = %q, want the label", got)
	}
	// The indicator names its type, so a busy field's label is off unless
	// asked for.
	shown := true
	if (KanbanCardField{Busy: "run"}).LabelShown() {
		t.Error("a busy field shows its label by default")
	}
	if !(KanbanCardField{Busy: "run", ShowLabel: &shown}).LabelShown() {
		t.Error("show_label: true does not show a busy field's label")
	}
}

// TestValidateConfig_ListBusyColumn pins the load-time shape rules for a
// list busy column (TKT-TU3XH4).
func TestValidateConfig_ListBusyColumn(t *testing.T) {
	title := ListColumn{Property: "title"}
	tests := []struct {
		name    string
		columns []ListColumn
		wantErr string // substring; "" means valid
	}{
		{"alone", []ListColumn{title, {Busy: "run"}}, ""},
		{"with label", []ListColumn{title, {Busy: "run", Label: "Agent"}}, ""},
		{"with property", []ListColumn{title, {Busy: "run", Property: "status"}}, "busy cannot be combined"},
		{"with relation", []ListColumn{title, {Busy: "run", Relation: "blocks"}}, "busy cannot be combined"},
		{"with direction", []ListColumn{title, {Busy: "run", Direction: "incoming"}}, "busy cannot be combined"},
		{"with face", []ListColumn{title, {Busy: "run", Face: true}}, "busy cannot be combined"},
		{"with link", []ListColumn{title, {Busy: "run", Link: "detail"}}, "busy cannot be combined"},
		{"with sortable", []ListColumn{title, {Busy: "run", Sortable: true}}, "busy cannot be combined"},
		{"twice", []ListColumn{title, {Busy: "run"}, {Busy: "run"}},
			`list "test": column[2]: a list has at most one busy column`},
		{"first column", []ListColumn{{Busy: "run"}, title},
			`list "test": column[0]: the first column is the row title and cannot be busy`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Lists: map[string]List{
				"test": {EntityType: "ticket", Columns: tc.columns},
			}}
			err := ValidateConfig([]byte(`version: "1.0"`), cfg, testMetamodel())
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("want error containing %q, got %v", tc.wantErr, err)
			}
			if strings.Contains(tc.wantErr, "combined") && !strings.Contains(err.Error(), `list "test": column[1]`) {
				t.Errorf("error does not name the column: %v", err)
			}
		})
	}
}

// TestValidateConfig_BusyColumnOnlyOnLists pins that dashboard card columns
// and view section columns refuse `busy` (TKT-TU3XH4), whatever the card's
// source or display and whether or not the section's source resolves, and
// that each busy column is reported once.
func TestValidateConfig_BusyColumnOnlyOnLists(t *testing.T) {
	const want = "busy is only supported on list columns"
	busy := ListColumn{Busy: "run"}
	listCard := DashboardCard{Title: "T", List: "all", Display: "table", Columns: []ListColumn{{Property: "title"}, busy}}
	lists := map[string]List{"all": {EntityType: "ticket", Columns: []ListColumn{{Property: "title"}}}}
	mentions := []ViewTraverse{{From: "entry", MentionedBy: true, CollectAs: "mentions"}}
	nested := []ViewTraverse{
		{From: "entry", Follow: "blocks", CollectAs: "blocked"},
		{From: "blocked", Follow: "blocks", CollectAs: "deeper"},
	}
	view := func(traverse []ViewTraverse, s ViewSection) map[string]ViewConfig {
		return map[string]ViewConfig{"v": {Entry: ViewEntry{Type: "ticket"}, Traverse: traverse, Sections: []ViewSection{s}}}
	}

	tests := []struct {
		name   string
		cfg    *Config
		wantAt string
	}{
		{"default dashboard", &Config{Lists: lists, Dashboard: &DashboardConfig{Cards: []DashboardCard{listCard}}},
			`dashboard: card[0] "T" column[1]`},
		{"named dashboard", &Config{Lists: lists, Dashboards: map[string]DashboardConfig{
			"ops": {Cards: []DashboardCard{listCard}},
		}}, `dashboards[ops]: card[0] "T" column[1]`},
		{"query card", &Config{Dashboard: &DashboardConfig{Cards: []DashboardCard{
			{Title: "Q", Query: "type:ticket", Display: "table", Columns: []ListColumn{{Property: "title"}, busy}},
		}}}, `dashboard: card[0] "Q" column[1]`},
		{"list card with display list", &Config{Lists: lists, Dashboard: &DashboardConfig{Cards: []DashboardCard{
			{Title: "L", List: "all", Display: "list", Columns: []ListColumn{busy}},
		}}}, `dashboard: card[0] "L" column[0]`},
		{"section columns", &Config{Views: view(mentions, ViewSection{
			Source: "mentions", Display: "table", Columns: []ListColumn{{Property: "title"}, busy},
		})}, `view "v": section[0] column[1]`},
		{"section with an unresolvable source", &Config{Views: view(mentions, ViewSection{
			Source: "nowhere", Display: "table", Columns: []ListColumn{busy},
		})}, `view "v": section[0] column[0]`},
		{"parent_columns", &Config{Views: view(nested, ViewSection{
			Source: "blocked", Display: DisplayNested, Children: "deeper",
			ParentColumns: map[string][]ListColumn{"ticket": {busy}},
		})}, `view "v": section[0] parent_columns.ticket[0]`},
		{"child_columns", &Config{Views: view(nested, ViewSection{
			Source: "blocked", Display: DisplayNested, Children: "deeper",
			ChildColumns: map[string][]ListColumn{"ticket": {busy}},
		})}, `view "v": section[0] child_columns.ticket[0]`},
		{"columns_by_type", &Config{Views: view(mentions, ViewSection{
			Source: "mentions", Display: "table", Columns: []ListColumn{{Property: "name"}},
			ColumnsByType: map[string][]ListColumn{"ticket": {{Property: "title"}, busy}},
		})}, `view "v": section[0] columns_by_type.ticket[1]`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateConfig([]byte(`version: "1.0"`), tc.cfg, testMetamodel())
			var cve *ConfigValidationError
			if !errors.As(err, &cve) {
				t.Fatalf("want a ConfigValidationError, got %v", err)
			}
			n := 0
			for _, e := range cve.Errors {
				if strings.Contains(e, want) {
					n++
					if !strings.Contains(e, tc.wantAt) {
						t.Errorf("error %q does not name %q", e, tc.wantAt)
					}
				}
			}
			if n != 1 {
				t.Errorf("want exactly one %q error, got %d in %v", want, n, cve.Errors)
			}
		})
	}
}

// TestValidateApp_WorldSwitcher pins app.world_switcher's allowlist
// (TKT-H0TFDWU): a typo must fail at load rather than leave the switcher
// where it was.
func TestValidateApp_WorldSwitcher(t *testing.T) {
	for _, v := range []string{"", "header", "none"} {
		if errs := validateWorldSwitcher(v); len(errs) != 0 {
			t.Errorf("validateWorldSwitcher(%q) = %v, want no errors", v, errs)
		}
	}
	for _, v := range []string{"sidebar", "Header", "detail", " none"} {
		errs := validateWorldSwitcher(v)
		if len(errs) != 1 || !strings.Contains(errs[0], "app.world_switcher") ||
			!strings.Contains(errs[0], `"header" or "none"`) {

			t.Errorf("validateWorldSwitcher(%q) = %v, want one error naming the key and the values", v, errs)
		}
	}
}

func TestDashboardFlyoutDestination(t *testing.T) {
	for _, d := range []DashboardRef{"mine", DefaultDashboard, ""} {
		entry := NavigationEntry{Dashboard: d, NavPlacement: NavPlacement{Open: NavOpenFlyout}}
		if ok := len(validateNavOpen(entry, "Mine")) == 0; ok != (d == "mine") {
			t.Errorf("dashboard %q allowed = %v", d, ok)
		}
	}
}
