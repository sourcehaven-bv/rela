//go:build sqlite

package relaapp

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/pkg/relaapp/document"
)

// A document held by one LocalProject cannot be opened again, nor exported
// from, until it closes.
func TestOpenLocal_InUse(t *testing.T) {
	ctx := context.Background()
	tmpl := newProject(t, true)
	dest := t.TempDir() + "/Notes.rela"
	require.NoError(t, document.Create(ctx, tmpl, dest))

	l := open(t, dest)
	_, err := OpenLocal(ctx, dest)
	require.ErrorIs(t, err, ErrInUse)
	_, err = document.ExportConfig(ctx, l.Opened(), t.TempDir())
	require.ErrorIs(t, err, document.ErrInUse)

	require.NoError(t, l.Close())
	rep, err := document.ExportConfig(ctx, l.Opened(), t.TempDir())
	require.NoError(t, err)
	assert.NotEmpty(t, rep.Summary)
}
