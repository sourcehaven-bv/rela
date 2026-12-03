//go:build sqlite

package localproject

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// useTestDocumentsRoot keeps document workspaces in a temporary directory.
func useTestDocumentsRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	prev := documentsRoot
	documentsRoot = func() (string, error) { return root, nil }
	t.Cleanup(func() { documentsRoot = prev })
	return root
}

func TestIsRelaDocument(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "Budget.rela")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	bundle := filepath.Join(dir, "Old.rela")
	require.NoError(t, os.Mkdir(bundle, 0o755))
	other := filepath.Join(dir, "notes.txt")
	require.NoError(t, os.WriteFile(other, nil, 0o600))

	assert.True(t, IsDocument(file))
	upper := filepath.Join(dir, "Upper.RELA")
	require.NoError(t, os.WriteFile(upper, nil, 0o600))
	assert.True(t, IsDocument(upper), "the extension is matched without regard to case")
	assert.False(t, IsDocument(bundle), "a .rela folder is a project folder, not a document")
	assert.False(t, IsDocument(other))
	assert.False(t, IsDocument(filepath.Join(dir, "missing.rela")))
	assert.Equal(t, "Budget", DocumentName(file))
}

func TestDocumentContext(t *testing.T) {
	wsRoot := useTestDocumentsRoot(t)
	dir := t.TempDir()
	a := filepath.Join(dir, "A.rela")
	b := filepath.Join(dir, "B.rela")

	pa, err := DocumentContext(a)
	require.NoError(t, err)
	assert.Equal(t, a, pa.DatabaseFile)
	assert.Equal(t, wsRoot, filepath.Dir(pa.Root), "the workspace is private, not next to the file")
	assert.DirExists(t, pa.CacheDir)

	again, err := DocumentContext(a)
	require.NoError(t, err)
	assert.Equal(t, pa.Root, again.Root, "reopening finds the same workspace")

	pb, err := DocumentContext(b)
	require.NoError(t, err)
	assert.NotEqual(t, pa.Root, pb.Root, "each document has its own workspace")
}
