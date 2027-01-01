package localbackend

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
)

func TestReplicaRows(t *testing.T) {
	testReplicaRows(t, func(_ *testing.T, src string) string { return src })
}

func testReplicaRows(t *testing.T, storage func(*testing.T, string) string) {
	t.Helper()
	ctx := t.Context()
	src := newProject(t, true)
	p := openLocal(t, storage(t, src))
	snapshot, err := p.ReplicaRows(ctx)
	require.NoError(t, err)
	require.Empty(t, snapshot.Rows)
	row := relaapp.ReplicaRow{ID: "DOC-42", Type: "doc", Content: "**First**", Properties: map[string]json.RawMessage{"title": json.RawMessage(`"Local"`)}}
	require.Error(t, p.ApplyReplicaRow(ctx, "other", row, false))
	require.Error(t, p.ApplyReplicaRow(ctx, snapshot.Shape, row, true))
	require.NoError(t, p.ApplyReplicaRow(ctx, snapshot.Shape, row, false))
	require.Error(t, p.ApplyReplicaRow(ctx, snapshot.Shape, row, false))
	next, err := p.ReplicaRows(ctx)
	require.NoError(t, err)
	require.Len(t, next.Rows, 1)
	row = next.Rows[0]
	require.Equal(t, "**First**", row.Content)
	row.Content = "Second"
	require.NoError(t, p.ApplyReplicaRow(ctx, next.Shape, row, false))
	require.Error(t, p.ApplyReplicaRow(ctx, next.Shape, row, true))
	final, err := p.ReplicaRows(ctx)
	require.NoError(t, err)
	require.Equal(t, "Second", final.Rows[0].Content)
	require.NoError(t, p.ApplyReplicaRow(ctx, next.Shape, final.Rows[0], true))
	require.NoError(t, p.Close())
	_, err = p.ReplicaRows(ctx)
	require.ErrorIs(t, err, relaapp.ErrClosed)
}

func TestReplicaEdge(t *testing.T) {
	testReplicaEdge(t, func(_ *testing.T, src string) string { return src })
}

func testReplicaEdge(t *testing.T, storage func(*testing.T, string) string) {
	t.Helper()
	ctx := t.Context()
	src := newProject(t, true)
	writeTestFile(t, src, "schema.yaml", testSchema+"relations:\n  links:\n    label: Links\n    from: [doc]\n    to: [doc]\n    orderable: outgoing\n")
	p := openLocal(t, storage(t, src))
	snap, err := p.ReplicaRows(ctx)
	require.NoError(t, err)
	for _, id := range []string{"DOC-1", "DOC-2"} {
		require.NoError(t, p.ApplyReplicaRow(ctx, snap.Shape, relaapp.ReplicaRow{ID: id, Type: "doc", Properties: map[string]json.RawMessage{"title": json.RawMessage(`"Doc"`)}}, false))
	}
	edge := relaapp.ReplicaRow{ID: "DOC-1", To: "DOC-2", Type: "links"}
	require.NoError(t, p.ApplyReplicaRow(ctx, snap.Shape, edge, false))
	snap, err = p.ReplicaRows(ctx)
	require.NoError(t, err)
	require.Len(t, snap.Rows, 3)
	edge = snap.Rows[2]
	require.Equal(t, "DOC-2", edge.To)
	changed := edge
	changed.Content = "details"
	require.NoError(t, p.ApplyReplicaRow(ctx, snap.Shape, changed, false))
	require.Error(t, p.ApplyReplicaRow(ctx, snap.Shape, edge, true))
	snap, err = p.ReplicaRows(ctx)
	require.NoError(t, err)
	require.NoError(t, p.ApplyReplicaRow(ctx, snap.Shape, snap.Rows[2], true))
}
