//go:build !postgres && !memorybackend && !sqlite

package relaserver

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/configedit"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
)

const screensSchema = `version: "1.0"
types:
  priority:
    values: [low, high]
entities:
  feature:
    label: Feature
    id_prefix: FEAT
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      status:
        type: enum
        values: [draft, approved, in_progress]
        labels:
          draft: Draft
          approved: Approved
          in_progress: In progress
      priority:
        type: priority
    query_scopes:
      in_flight: "entity.status == 'in_progress'"
`

const screensDataEntry = `app:
  name: Features

# The lists people read.
lists:
  features:
    entity_type: feature
    title: "Features"
    columns:
      - property: title
      - property: status   # shown as a badge
    filter_controls:
      - property: status
      - property: priority

  drafts:
    entity_type: feature
    title: Drafts
    columns:
      - property: title
    filters:
      - property: status
        operator: "="
        value: draft

kanbans:
  feature-board:
    entity_type: feature
    title: "Feature Board"
    column_property: status
    columns:
      - value: draft
        label: Draft
      - value: approved
        label: Approved
    card:
      title: title
    add_column: true

  # Shares the column values with feature-board.
  review-board:
    entity_type: feature
    title: Review Board
    column_property: status
    columns:
      - value: approved
        label: Approved
      - value: in_progress
        label: In progress
    card:
      title: title

navigation:
  - label: "Features"
    list: features
  - label: Feature Board
    kanban: feature-board
`

const screensACL = `roles:
  admin:
    read: [feature]
    write: [feature]
    permissions: [config:edit]
assignments:
  ada: admin
`

// screensServer starts a Configure server over a project with an inline
// enum board, two lists and a navigation. The comments in screensDataEntry
// are there so the byte comparisons prove that comments survive a save.
func screensServer(t *testing.T) (srv *server, dir string) {
	t.Helper()
	dir = t.TempDir()
	for name, body := range map[string]string{
		"schema.yaml":     screensSchema,
		"data-entry.yaml": screensDataEntry,
		"acl.yaml":        screensACL,
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
	}
	return startConfigServer(t, dir), dir
}

// configSnapshot is the Configure snapshot as the browser reads it.
type configSnapshot struct {
	version   string
	schema    *configedit.Map
	dataEntry *configedit.Map
}

func readConfigSnapshot(t *testing.T, srv *server) configSnapshot {
	t.Helper()
	rec := call(t, srv, "ada", http.MethodGet, httpapi.ConfigurePath, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var raw struct {
		Version   string          `json:"version"`
		Schema    json.RawMessage `json:"schema"`
		DataEntry json.RawMessage `json:"data_entry"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &raw))
	schema, err := configedit.UnmarshalTree(raw.Schema)
	require.NoError(t, err)
	dataEntry, err := configedit.UnmarshalTree(raw.DataEntry)
	require.NoError(t, err)
	return configSnapshot{version: raw.Version, schema: schema.(*configedit.Map), dataEntry: dataEntry.(*configedit.Map)}
}

// saveConfig posts one Configure save with the trees that are set and
// requires it to be saved.
func saveConfig(t *testing.T, srv *server, version string, schema, dataEntry *configedit.Map) {
	t.Helper()
	draft := configedit.Draft{BaseVersion: version}
	if schema != nil {
		raw, err := json.Marshal(schema)
		require.NoError(t, err)
		draft.Schema = raw
	}
	if dataEntry != nil {
		raw, err := json.Marshal(dataEntry)
		require.NoError(t, err)
		draft.DataEntry = raw
	}
	rec := call(t, srv, "ada", http.MethodPost, httpapi.ConfigurePath+"/save", draft)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var res configedit.Result
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
	require.True(t, res.Saved, rec.Body.String())
	require.Empty(t, res.Problems)
	require.Nil(t, res.Migration, "a screen edit needs no data migration")
	require.False(t, res.Incomplete)
}

func mapAt(t *testing.T, m *configedit.Map, path ...string) *configedit.Map {
	t.Helper()
	cur := m
	for _, key := range path {
		v, ok := cur.Get(key)
		require.True(t, ok, "missing %s in %v", key, path)
		next, ok := v.(*configedit.Map)
		require.True(t, ok, "%s in %v is not a mapping", key, path)
		cur = next
	}
	return cur
}

func appendItem(t *testing.T, m *configedit.Map, key string, item any) {
	t.Helper()
	v, ok := m.Get(key)
	require.True(t, ok, "missing %s", key)
	list, ok := v.([]any)
	require.True(t, ok, "%s is not a list", key)
	m.Set(key, append(list, item))
}

func readProjectFile(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err)
	return string(b)
}

// replaceOnce returns s with the one occurrence of old replaced by new.
func replaceOnce(t *testing.T, s, old, replacement string) string {
	t.Helper()
	require.Equal(t, 1, strings.Count(s, old), "want exactly one %q", old)
	return strings.Replace(s, old, replacement, 1)
}

// TestConfigure_AddBoardColumn pins the save behind a board's "Add column"
// (TKT-1X5G3BP, e2e kanban-add-column "adds a column and keeps it in the
// schema and the board"): one save adds the value to the inline enum in
// schema.yaml and the column to the board in data-entry.yaml, touches no
// other line, and the new generation serves the third column.
func TestConfigure_AddBoardColumn(t *testing.T) {
	srv, dir := screensServer(t)
	schemaBefore := readProjectFile(t, dir, "schema.yaml")
	dataEntryBefore := readProjectFile(t, dir, "data-entry.yaml")

	snap := readConfigSnapshot(t, srv)
	status := mapAt(t, snap.schema, "entities", "feature", "properties", "status")
	appendItem(t, status, "values", "in_review")
	mapAt(t, status, "labels").Set("in_review", "In review")
	appendItem(t, mapAt(t, snap.dataEntry, "kanbans", "feature-board"), "columns",
		mapOf("value", "in_review", "label", "In review"))
	saveConfig(t, srv, snap.version, snap.schema, snap.dataEntry)

	wantSchema := replaceOnce(t, schemaBefore,
		"        values: [draft, approved, in_progress]\n",
		"        values: [draft, approved, in_progress, in_review]\n")
	wantSchema = replaceOnce(t, wantSchema,
		"          in_progress: In progress\n",
		"          in_progress: In progress\n          in_review: In review\n")
	require.Equal(t, wantSchema, readProjectFile(t, dir, "schema.yaml"))

	wantDataEntry := replaceOnce(t, dataEntryBefore,
		"        label: Approved\n    card:\n      title: title\n    add_column: true\n",
		"        label: Approved\n      - value: in_review\n        label: In review\n"+
			"    card:\n      title: title\n    add_column: true\n")
	require.Equal(t, wantDataEntry, readProjectFile(t, dir, "data-entry.yaml"))

	next := srv.cur.Load()
	require.Contains(t, next.svc.Meta().Entities["feature"].Properties["status"].Values, "in_review")
	columns := next.app.Cfg().Kanbans["feature-board"].Columns
	require.Len(t, columns, 3)
	require.Equal(t, "In review", columns[2].Label)
}

// TestConfigure_ScreenEditsKeepTheRest pins three Configure saves of
// data-entry.yaml (e2e configure "a board column header is saved to the
// screens", "a list keeps several sort keys and its filters", "a sidebar
// group lists the records of a query scope"): the saved keys land where the
// screen put them, and every other byte of the file stays as it was.
func TestConfigure_ScreenEditsKeepTheRest(t *testing.T) {
	tests := []struct {
		name  string
		edit  func(t *testing.T, dataEntry *configedit.Map)
		added string
		want  func(t *testing.T, before string) string
		// after and before are the lines that bound the block the added
		// keys belong in; an empty before means the block runs to the end.
		after, before string
	}{
		{
			name: "board column label",
			edit: func(t *testing.T, dataEntry *configedit.Map) {
				t.Helper()
				v, _ := mapAt(t, dataEntry, "kanbans", "feature-board").Get("columns")
				v.([]any)[1].(*configedit.Map).Set("label", "Signed off")
			},
			want: func(t *testing.T, before string) string {
				t.Helper()
				return replaceOnce(t, before,
					"        label: Approved\n    card:\n      title: title\n    add_column: true\n",
					"        label: Signed off\n    card:\n      title: title\n    add_column: true\n")
			},
		},
		{
			name: "list sort keys, query scope and filters",
			edit: func(t *testing.T, dataEntry *configedit.Map) {
				t.Helper()
				features := mapAt(t, dataEntry, "lists", "features")
				features.Set("sort", []any{
					mapOf("property", "priority"),
					mapOf("property", "status", "direction", "desc"),
				})
				features.Set("query_scope", "in_flight")
				features.Set("filters", []any{mapOf("property", "priority", "operator", "=", "value", "high")})
			},
			added: "    sort:\n      - property: priority\n      - property: status\n        direction: desc\n" +
				"    query_scope: in_flight\n" +
				"    filters:\n      - property: priority\n        operator: =\n        value: high\n",
			after:  "\n  features:\n",
			before: "\n  drafts:\n",
		},
		{
			name: "sidebar group of a query scope",
			edit: func(t *testing.T, dataEntry *configedit.Map) {
				t.Helper()
				appendItem(t, dataEntry, "navigation", mapOf("group", "In flight",
					"items", []any{mapOf("entities", "feature", "query_scope", "in_flight")}))
			},
			added: "  - group: In flight\n    items:\n      - entities: feature\n        query_scope: in_flight\n",
			after: "\nnavigation:\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, dir := screensServer(t)
			before := readProjectFile(t, dir, "data-entry.yaml")
			snap := readConfigSnapshot(t, srv)
			tc.edit(t, snap.dataEntry)
			saveConfig(t, srv, snap.version, nil, snap.dataEntry)
			after := readProjectFile(t, dir, "data-entry.yaml")

			if tc.want != nil {
				require.Equal(t, tc.want(t, before), after)
				return
			}
			at := strings.Index(after, tc.added)
			require.GreaterOrEqual(t, at, 0, "the saved keys are missing:\n%s", after)
			start := strings.Index(after, tc.after)
			require.GreaterOrEqual(t, start, 0, "anchor %q is missing:\n%s", tc.after, after)
			require.Greater(t, at, start, "the saved keys are outside their block:\n%s", after)
			if tc.before != "" {
				end := strings.Index(after, tc.before)
				require.GreaterOrEqual(t, end, 0, "anchor %q is missing:\n%s", tc.before, after)
				require.Less(t, at, end, "the saved keys are outside their block:\n%s", after)
			}
			require.Equal(t, before, replaceOnce(t, after, tc.added, ""), "the save changed other lines")
		})
	}
}
