//go:build sqlite

package localbackend

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
)

func TestLocalHistory(t *testing.T) {
	useTestDocumentsRoot(t)
	ctx := t.Context()
	src := newProject(t, true)
	writeTestFile(t, src, "entities/docs/DOC-1.md", "---\nid: DOC-1\ntype: doc\ntitle: First\n---\n")
	path := filepath.Join(t.TempDir(), "History.rela")
	require.NoError(t, NewDocument(ctx, src, path))
	p := openLocal(t, path)
	const tag = "sync/test"
	for _, id := range []string{"DOC-1@draft", "DOC-1@", ""} {
		_, err := p.VersionByTag(ctx, id, tag)
		require.Error(t, err)
		require.Error(t, p.TagCurrent(ctx, id, tag, nil))
	}
	props, err := p.VersionByTag(ctx, "DOC-1", tag)
	require.NoError(t, err)
	require.Nil(t, props)
	require.Error(t, p.TagCurrent(ctx, "DOC-1", tag, map[string]string{"title": "stale"}))
	require.NoError(t, p.TagCurrent(ctx, "DOC-1", tag, map[string]string{"title": "First"}))
	require.NoError(t, p.Close())
	_, err = p.VersionByTag(ctx, "DOC-1", tag)
	require.ErrorIs(t, err, relaapp.ErrClosed)
	require.ErrorIs(t, p.TagCurrent(ctx, "DOC-1", tag, nil), relaapp.ErrClosed)
	props, err = openLocal(t, path).VersionByTag(ctx, "DOC-1", tag)
	require.NoError(t, err)
	require.Equal(t, "First", props["title"])
}
