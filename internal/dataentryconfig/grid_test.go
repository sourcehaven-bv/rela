package dataentryconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

const gridSchema = `
version: "1.0"
entities:
  person:
    label: Person
    id_type: manual
    properties:
      name: { type: string }
  site:
    label: Site
    id_type: manual
    properties:
      name: { type: string }
records:
  hours:
    owner: person
    mutable: true
    fields:
      hours: { type: decimal, scale: 2 }
      project: { type: string }
      kind: { type: enum, values: [work, leave] }
      day: { type: date }
  teamed:
    owner: person
    mutable: true
    fields:
      hours: { type: decimal }
      team: { type: string, required: true }
  strict:
    owner: person
    mutable: true
    fields:
      hours: { type: decimal }
      note: { type: string, required: true }
  log:
    owner: person
    fields:
      hours: { type: decimal }
`

func TestValidateGrids(t *testing.T) {
	meta, err := metamodel.Parse([]byte(gridSchema))
	require.NoError(t, err)
	good := Grid{Records: "hours", Value: "hours", Owners: "people"}
	tests := []struct {
		name   string
		mutate func(*Grid)
		want   string
	}{
		{"valid", func(*Grid) {}, ""},
		{"other required field", func(g *Grid) { g.Records = "strict" }, `requires field "note"`},
		{"required row field", func(g *Grid) { g.Records, g.RowField = "teamed", "team" }, `row_field "team" is required`},
		{"string row field", func(g *Grid) { g.RowField = "project" }, ""},
		{"enum row field", func(g *Grid) { g.RowField = "kind" }, ""},
		{"unknown record type", func(g *Grid) { g.Records = "nope" }, `unknown record type "nope"`},
		{"not mutable", func(g *Grid) { g.Records = "log" }, "is not mutable"},
		{"value not numeric", func(g *Grid) { g.Value = "project" }, `value "project" is not an integer or decimal`},
		{"unknown value", func(g *Grid) { g.Value = "nope" }, `value "nope"`},
		{"unknown owners list", func(g *Grid) { g.Owners = "nope" }, `unknown list "nope"`},
		{"owners of another type", func(g *Grid) { g.Owners = "sites" }, "but hours rows belong to person"},
		{"date row field", func(g *Grid) { g.RowField = "day" }, `row_field "day" is not a string or enum`},
		{"unknown row field", func(g *Grid) { g.RowField = "nope" }, `row_field "nope"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := good
			tc.mutate(&g)
			cfg := &Config{
				Lists: map[string]List{"people": {EntityType: "person"}, "sites": {EntityType: "site"}},
				Grids: map[string]Grid{"week": g},
			}
			errs := validateGrids(cfg, meta)
			if tc.want == "" {
				require.Empty(t, errs)
				return
			}
			require.Len(t, errs, 1)
			require.Contains(t, errs[0], tc.want)
			require.True(t, strings.HasPrefix(errs[0], `grid "week": `), errs[0])
		})
	}
}

// TestRecordGridExampleValidates keeps examples/record-grid loading: an
// example people copy must not teach a config the server refuses.
func TestRecordGridExampleValidates(t *testing.T) {
	dir := filepath.Join("..", "..", "examples", "record-grid")
	schema, err := os.ReadFile(filepath.Join(dir, "schema.yaml"))
	require.NoError(t, err)
	meta, err := metamodel.Parse(schema)
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(dir, "data-entry.yaml"))
	require.NoError(t, err)
	var cfg Config
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	require.NoError(t, ValidateConfig(data, &cfg, meta))
	require.Len(t, cfg.Grids, 2)
}
