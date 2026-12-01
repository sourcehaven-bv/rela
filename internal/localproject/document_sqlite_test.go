//go:build sqlite

package localproject

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/entity"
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

	pa, err := documentContext(a)
	require.NoError(t, err)
	assert.Equal(t, a, pa.DatabaseFile)
	assert.Equal(t, a, appbuild.DatabasePath(pa), "the document is the database")
	assert.Equal(t, wsRoot, filepath.Dir(pa.Root), "the workspace is private, not next to the file")
	assert.DirExists(t, pa.CacheDir)

	again, err := documentContext(a)
	require.NoError(t, err)
	assert.Equal(t, pa.Root, again.Root, "reopening finds the same workspace")

	pb, err := documentContext(b)
	require.NoError(t, err)
	assert.NotEqual(t, pa.Root, pb.Root, "each document has its own workspace")
}

// A document made from a template carries its config and data, opens
// without the template folder, and is not shadowed by a schema.yaml that
// happens to sit beside it.
func TestNewDocumentFromTemplate(t *testing.T) {
	useTestDocumentsRoot(t)
	tmpl := t.TempDir()
	writeTestFile(t, tmpl, "schema.yaml", testSchema)
	writeTestFile(t, tmpl, "data-entry.yaml", testDataEntry)
	writeTestFile(t, tmpl, "entities/docs/DOC-1.md", "---\nid: DOC-1\ntype: doc\ntitle: First\n---\n")

	dir := t.TempDir()
	writeTestFile(t, dir, "schema.yaml", "not: [a schema")
	dest := filepath.Join(dir, "Budget.rela")
	require.NoError(t, NewDocumentFromTemplate(context.Background(), tmpl, dest))
	require.True(t, IsDocument(dest))
	require.NoError(t, os.RemoveAll(tmpl))

	p, err := Open(dest, nil)
	require.NoError(t, err)
	want, err := filepath.EvalSymlinks(dest)
	require.NoError(t, err)
	assert.Equal(t, want, p.Opened())
	assert.Equal(t, "Budget", p.Name())
	got, err := p.svc.Store().GetEntity(context.Background(), entity.Ref{ID: "DOC-1"})
	require.NoError(t, err)
	assert.Equal(t, "First", got.Properties["title"])
	require.NoError(t, p.Close())

	out := t.TempDir()
	_, err = RunDatabaseOp(context.Background(), ExportConfigOp, dest, out)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(out, "schema.yaml"))

	err = NewDocumentFromTemplate(context.Background(), out, dest)
	require.ErrorContains(t, err, "already exists")
}

func TestNewDocumentFromTemplate_RefusesAndCleansUp(t *testing.T) {
	useTestDocumentsRoot(t)
	dir := t.TempDir()

	noSchema := t.TempDir()
	writeTestFile(t, noSchema, "data-entry.yaml", testDataEntry)
	dest := filepath.Join(dir, "A.rela")
	require.ErrorContains(t, NewDocumentFromTemplate(context.Background(), noSchema, dest), "no schema.yaml")
	assert.NoFileExists(t, dest)

	badData := t.TempDir()
	writeTestFile(t, badData, "schema.yaml", testSchema)
	writeTestFile(t, badData, "entities/docs/DOC-1.md", "---\nid: [DOC-1\n---\n")
	dest = filepath.Join(dir, "B.rela")
	require.Error(t, NewDocumentFromTemplate(context.Background(), badData, dest))
	assert.NoFileExists(t, dest, "a failed creation leaves no half-made document")
}

// A document with no data-entry.yaml is set up inside the document, so the
// generated config travels with it.
func TestDocument_SetupStoresConfigInside(t *testing.T) {
	useTestDocumentsRoot(t)
	tmpl := t.TempDir()
	writeTestFile(t, tmpl, "schema.yaml", testSchema)
	dir := t.TempDir()
	dest := filepath.Join(dir, "Notes.rela")
	require.NoError(t, NewDocumentFromTemplate(context.Background(), tmpl, dest))

	p, err := Open(dest, nil)
	require.NoError(t, err)
	require.True(t, p.NeedsSetup())
	require.NoError(t, p.WriteSetup(context.Background(), "Notes"))
	reopened := openTest(t, dest)
	require.False(t, reopened.NeedsSetup())
	assert.Equal(t, "Notes", reopened.Name())
	assert.NoFileExists(t, filepath.Join(dir, "data-entry.yaml"))
}
