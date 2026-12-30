package dataentryconfig

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestTablePath(t *testing.T) {
	meta := testMetamodel()
	cfg := sectionCreateConfig(nil)
	view := cfg.Views["ticket_detail"]
	view.Sections[0] = ViewSection{Source: "entry", Display: "table", Columns: []ListColumn{{Property: "belongs-to.description"}}}
	check := func() string { return strings.Join(validateViews(cfg, meta), "\n") }
	require.Contains(t, check(), "max_outgoing")
	rel := meta.Relations["belongs-to"]
	rel.MaxOutgoing = new(1)
	meta.Relations["belongs-to"] = rel
	require.Empty(t, check())
	col := &view.Sections[0].Columns[0]
	col.Render = "input"
	require.Contains(t, check(), "read-only")
	col.Render = ""
	col.Property = "belongs-to.nonexistent"
	require.Contains(t, check(), "unknown property")
	col.Property = "missing.name"
	require.Contains(t, check(), "outgoing relation")
	col.Property = "belongs-to.description"
	meta.Entities["category"].Properties["description"] = metamodel.PropertyDef{Rollup: &metamodel.RollupDef{}}
	require.Contains(t, check(), "rollup")
	rel.To = append(rel.To, "ticket")
	meta.Relations["belongs-to"] = rel
	require.Contains(t, check(), "one target type")
	meta.Entities["ticket"].Properties[col.Property] = meta.Entities["ticket"].Properties["title"]
	require.Empty(t, check())
	path, err := ResolveTablePath(meta, "ticket", *col)
	require.NoError(t, err)
	require.Empty(t, path.Relation)
}

func TestTablePathRequiresSingleSource(t *testing.T) {
	cfg := sectionCreateConfig(nil, ViewTraverse{From: "entry", Follow: "relates-to", CollectAs: "items"})
	view := cfg.Views["ticket_detail"]
	view.Sections[0] = ViewSection{Source: "items", Display: "table", Columns: []ListColumn{{Property: "belongs-to.description"}}}
	require.Contains(t, validateOneView(t, cfg), "requires one row type")
}

func TestTablePathMultipleSteps(t *testing.T) {
	meta := testMetamodel()
	rel := meta.Relations["belongs-to"]
	rel.MaxOutgoing = new(1)
	meta.Relations["belongs-to"] = rel
	meta.Relations["parent"] = metamodel.RelationDef{From: []string{"category"}, To: []string{"category"}, MaxOutgoing: new(1)}
	col := ListColumn{Property: "belongs-to.parent.parent.description"}
	path, err := ResolveTablePath(meta, "ticket", col)
	require.NoError(t, err)
	require.Len(t, path.More, 2)
	require.Equal(t, "description", path.Property)
	parent := meta.Relations["parent"]
	parent.MaxOutgoing = nil
	meta.Relations["parent"] = parent
	_, err = ResolveTablePath(meta, "ticket", col)
	require.ErrorContains(t, err, "max_outgoing")
	meta.Entities["category"].Properties["parent.parent.description"] = metamodel.PropertyDef{Type: "string"}
	path, err = ResolveTablePath(meta, "ticket", col)
	require.NoError(t, err)
	require.Empty(t, path.More)
	require.Equal(t, "parent.parent.description", path.Property)
}

func TestTablePathNamespace(t *testing.T) {
	meta := testMetamodel()
	rel := meta.Relations["belongs-to"]
	rel.MaxOutgoing = new(1)
	meta.Relations["catalog.belongs-to"] = rel
	col := ListColumn{Property: "catalog.belongs-to.description"}
	path, err := ResolveTablePath(meta, "ticket", col)
	require.NoError(t, err)
	require.Equal(t, "catalog.belongs-to", path.Relation)
	meta.Relations["catalog"] = rel
	_, err = ResolveTablePath(meta, "ticket", col)
	require.ErrorContains(t, err, "ambiguous")
}
