//go:build sqlite

package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/localproject"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
)

// A document held by one LocalProject cannot be opened again, nor exported
// from, until it closes.
func TestOpenLocal_InUse(t *testing.T) {
	ctx := context.Background()
	dest := t.TempDir() + "/Notes.rela"
	require.NoError(t, newDocumentFromTemplate(ctx, newProject(t, true), dest))

	l := openLocal(t, dest)
	_, err := relaapp.OpenLocal(ctx, LocalOpener{}, dest)
	require.ErrorIs(t, err, relaapp.ErrInUse)
	_, err = exportConfigOp(ctx, l.Opened(), t.TempDir())
	require.ErrorIs(t, err, localproject.ErrInUse)

	require.NoError(t, l.Close())
	summary, err := exportConfigOp(ctx, l.Opened(), t.TempDir())
	require.NoError(t, err)
	assert.NotEmpty(t, summary)
}
