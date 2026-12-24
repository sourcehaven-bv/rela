package v1

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// TestGroupedWireKeys pins the JSON keys, in order, of the types that keep
// part of their fields in embedded structs: every key when all fields are
// set, and the keys an empty value still sends. A named or reordered group
// would nest or move keys on the wire and still compile.
func TestGroupedWireKeys(t *testing.T) {
	for _, tc := range []struct {
		name, all, empty string
		value            any
	}{
		{
			name:  "Entity",
			value: &Entity{},
			empty: "id type properties",
			all: "_self _owner id type _title properties content relations included _actions " +
				"inaccessible _fields _relations _versions _task_item_conversions _comment_count " +
				"_lease _busy _group _updated _redacted _attachments _world _transitions mentions " +
				"_copies _conversions _faces warnings",
		},
		{
			name:  "Config",
			value: &Config{},
			empty: "app styles forms lists views kanbans navigation piles relation_toggles",
			all: "app about_description styles forms channels lists views entity_views kanbans " +
				"calendars gantts sankeys grids dashboard dashboards actions navigation spaces " +
				"builtins pages documents apps palette next_action_bands piles relation_toggles",
		},
		{
			name:  "ViewSection",
			value: &ViewSection{},
			empty: "heading sectionId display isEmpty isGrouped hasContent",
			all: "heading sectionId display isEmpty emptyMessage fields entities columns rows groups " +
				"isGrouped content hasContent tree truncated incomplete source relationOrder create " +
				"totals hide",
		},
		{
			name:  "Message",
			value: &Message{},
			empty: "seq rev",
			all: "seq rev type author at props reply_to reply_count last_reply_at inline batch " +
				"edited_at triggered_by removed action outputs mentions files _actions edit_until " +
				"release_after",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := topLevelKeys(t, tc.value); got != tc.empty {
				t.Errorf("empty %s sends %q, want %q", tc.name, got, tc.empty)
			}
			setFields(reflect.ValueOf(tc.value).Elem())
			if got := topLevelKeys(t, tc.value); got != tc.all {
				t.Errorf("full %s sends %q, want %q", tc.name, got, tc.all)
			}
		})
	}
}

// setFields gives every field of the struct v a value that `omitempty`
// keeps, descending into embedded structs.
func setFields(v reflect.Value) {
	for f, fv := range v.Fields() {
		switch f.Type.Kind() {
		case reflect.Struct:
			if f.Anonymous {
				setFields(fv)
			}
		case reflect.Pointer:
			fv.Set(reflect.New(f.Type.Elem()))
		case reflect.Slice:
			fv.Set(reflect.MakeSlice(f.Type, 1, 1))
		case reflect.Map:
			fv.Set(reflect.MakeMap(f.Type))
			fv.SetMapIndex(reflect.New(f.Type.Key()).Elem(), reflect.New(f.Type.Elem()).Elem())
		case reflect.String:
			fv.SetString("x")
		case reflect.Bool:
			fv.SetBool(true)
		default:
			fv.SetInt(1)
		}
	}
}

// topLevelKeys returns the keys of v's JSON object in wire order.
func topLevelKeys(t *testing.T, v any) string {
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
