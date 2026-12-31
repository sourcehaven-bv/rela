package dataentryconfig

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// notEncoded marks a type that is never encoded as JSON.
const notEncoded = "-"

// TestInlineGroupsKeepKeys pins the keys of the types whose fields sit in
// inline groups, and the order of those keys. A group must not nest its keys
// under its own name, and must not move them.
func TestInlineGroupsKeepKeys(t *testing.T) {
	for _, tc := range []struct {
		name, json, yaml string
		value            any
	}{
		{
			name:  "List",
			value: &List{Assign: &Assign{Relations: map[string]string{"x": "y"}}},
			yaml: "entity_type entity_types create_forms create_world title header footer " +
				"description empty_message columns sort filters filter_controls condition " +
				"query_scope create_form edit_form detail_view page_size actions " +
				"toolbar_actions export_render group_by order suggestions assign",
			json: "entity entities create_forms create_world title header footer " +
				"description empty_message columns default_sort filters filter_controls condition " +
				"query_scope create_form edit_form detail_view page_size actions " +
				"toolbar_actions export_render group_by order suggestions assign",
		},
		{
			name:  "Kanban",
			value: &Kanban{},
			yaml: "entity_type title header footer column_property columns_from columns " +
				"swimlane_property swimlanes cell_colors card layout column_summary edit_form " +
				"create_form quick_add add_column filters filter_controls condition query_scope " +
				"suggestions actions",
			json: "entity title header footer column_property columns_from columns " +
				"swimlane_property swimlanes cell_colors card layout column_summary edit_form " +
				"create_form quick_add add_column filters filter_controls condition query_scope " +
				"suggestions actions",
		},
		{
			name:  "NavigationEntry",
			value: &NavigationEntry{},
			yaml: "label list dashboard kanban calendar gantt sankey grid search settings " +
				"analysis action document page pile entities query_scope sort icon permission " +
				"open weight status group collapsed items items_from",
			json: "label list dashboard kanban calendar gantt sankey grid search settings " +
				"analysis action document page pile entities query_scope sort icon permission " +
				"open weight status group collapsed items items_from",
		},
		{
			name:  "DashboardCard",
			value: &DashboardCard{},
			yaml: "title list query display group_by property columns sort limit rows tone_by " +
				"colors rows_label columns_label rows_order columns_order match width hide_empty " +
				"permission scope records",
			json: "title list query display group_by property columns sort limit rows " +
				"matrix_columns tone_by colors rows_label columns_label rows_order columns_order " +
				"match width hide_empty permission scope records",
		},
		{
			name:  "Config",
			value: &Config{},
			json:  notEncoded,
			yaml: "version app git palette styles forms lists queries views entity_views " +
				"kanbans calendars gantts sankeys grids documents feeds caldav dashboard " +
				"dashboards commands actions webhooks navigation spaces builtins pages " +
				"next_action_bands next_actions next_action_surfaces account piles " +
				"relation_toggles header_buttons list_buttons entity_panels channels ui",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setEveryField(reflect.ValueOf(tc.value).Elem())
			if got := yamlKeys(t, tc.value); got != tc.yaml {
				t.Errorf("YAML keys are %q, want %q", got, tc.yaml)
			}
			if got := jsonKeys(t, tc.value); tc.json != notEncoded && got != tc.json {
				t.Errorf("JSON keys are %q, want %q", got, tc.json)
			}
		})
	}
}

// setEveryField gives every field below v a value that `omitempty` keeps.
// A slice or a map gets one zero element, and a nil pointer a zero value.
func setEveryField(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for _, f := range v.Fields() {
			if f.CanSet() {
				setEveryField(f)
			}
		}
	case reflect.Pointer:
		if !v.IsNil() {
			return
		}
		v.Set(reflect.New(v.Type().Elem()))
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem())
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int:
		v.SetInt(1)
	case reflect.Float64:
		v.SetFloat(1)
	default:
	}
}

// yamlKeys returns the top-level keys of v's YAML mapping, in order.
func yamlKeys(t *testing.T, v any) string {
	t.Helper()
	b, err := yaml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for i := 0; i < len(doc.Content[0].Content); i += 2 {
		keys = append(keys, doc.Content[0].Content[i].Value)
	}
	return strings.Join(keys, " ")
}

// jsonKeys returns the top-level keys of v's JSON object, in order.
func jsonKeys(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key.(string))
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			t.Fatal(err)
		}
	}
	return strings.Join(keys, " ")
}
