//go:build sqlite

package localbackend

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Sourcehaven-BV/rela/pkg/relaapp"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/localproject"
	"github.com/Sourcehaven-BV/rela/internal/project"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

// useTestDocumentsRoot keeps document workspaces under a temporary home.
func useTestDocumentsRoot(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

// localproject recognizes a folder project by the database file appbuild
// opens; the two names must agree.
func TestDatabaseFileName_MatchesAppbuild(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "schema.yaml", testSchema)
	paths, err := project.Discover(root, storage.NewSafeFS(storage.NewOsFS()))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(paths.CacheDir, localproject.DatabaseFileName), appbuild.DatabasePath(paths))

	useTestDocumentsRoot(t)
	doc := filepath.Join(t.TempDir(), "A.rela")
	pc, err := localproject.DocumentContext(doc)
	require.NoError(t, err)
	assert.Equal(t, doc, appbuild.DatabasePath(pc), "the document is the database")
}

// A project whose config lives only in its database is recognized, opens
// without the setup prompt, and round-trips its config and data through the
// import and export actions.
func TestDatabaseProject_OpensAndRoundTrips(t *testing.T) {
	src := t.TempDir()
	writeTestFile(t, src, "schema.yaml", testSchema)
	writeTestFile(t, src, "app.yaml", testDataEntry)
	writeTestFile(t, src, "entities/docs/DOC-1.md", "---\nid: DOC-1\ntype: doc\ntitle: First\n---\n")

	root := t.TempDir()
	require.False(t, localproject.IsProject(root), "an empty directory is not a project")
	fsys := storage.NewSafeFS(storage.NewOsFS())
	require.NoError(t, os.Mkdir(filepath.Join(root, project.CacheDir), 0o755))
	paths, err := project.Discover(root, fsys)
	require.NoError(t, err)
	_, err = appbuild.LoadProjectConfig(context.Background(), fsys, paths, src,
		appbuild.ConfigImportOptions{Audit: audit.Nop{}})
	require.NoError(t, err)
	require.True(t, localproject.IsProject(root), "a directory holding only rela.db is a project")

	p, err := openBackend(root, nil)
	require.NoError(t, err)
	require.False(t, p.NeedsSetup(), "app.yaml comes from the database")
	_, err = ExportConfig(context.Background(), root, t.TempDir())
	require.ErrorIs(t, err, localproject.ErrInUse, "the open project holds the database")
	require.NoError(t, p.Close())

	ctx := context.Background()
	summary, err := ImportData(ctx, root, src)
	require.NoError(t, err)
	assert.Contains(t, summary, "1 entities")

	out := t.TempDir()
	_, err = ExportConfig(ctx, root, out)
	require.NoError(t, err)
	_, err = ExportData(ctx, root, out)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(out, "schema.yaml"))
	assert.FileExists(t, filepath.Join(out, "app.yaml"))
	assert.FileExists(t, filepath.Join(out, "entities", "docs", "DOC-1.md"))

	_, err = ExportConfig(ctx, root, out)
	require.Error(t, err, "exporting over existing files is refused")

	_, err = ImportConfig(ctx, root, out)
	require.NoError(t, err)
	openTest(t, root)
}

// A project whose schema lives only in its database, with no
// app.yaml, can still be set up: setup reads the schema the services
// loaded, not the disk.
func TestDatabaseProject_SetupFromDatabaseSchema(t *testing.T) {
	src := t.TempDir()
	writeTestFile(t, src, "schema.yaml", testSchema)
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, project.CacheDir), 0o755))
	fsys := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover(root, fsys)
	require.NoError(t, err)
	_, err = appbuild.LoadProjectConfig(context.Background(), fsys, paths, src,
		appbuild.ConfigImportOptions{Audit: audit.Nop{}})
	require.NoError(t, err)

	p, err := openBackend(root, nil)
	require.NoError(t, err)
	require.True(t, p.NeedsSetup())
	assert.Equal(t, []string{"doc"}, p.Schema().EntityTypes)
	require.NoError(t, p.WriteSetup(context.Background(), "Test"))
	require.False(t, openTest(t, root).NeedsSetup())
}

// A document made from a template carries its config and data, opens
// without the template folder, and is not shadowed by a schema.yaml that
// happens to sit beside it.
func TestNewDocumentFromTemplate(t *testing.T) {
	useTestDocumentsRoot(t)
	tmpl := t.TempDir()
	writeTestFile(t, tmpl, "schema.yaml", testSchema)
	writeTestFile(t, tmpl, "app.yaml", testDataEntry)
	writeTestFile(t, tmpl, "entities/docs/DOC-1.md", "---\nid: DOC-1\ntype: doc\ntitle: First\n---\n")

	dir := t.TempDir()
	writeTestFile(t, dir, "schema.yaml", "not: [a schema")
	dest := filepath.Join(dir, "Budget.rela")
	require.NoError(t, NewDocument(context.Background(), tmpl, dest))
	require.True(t, localproject.IsDocument(dest))
	require.NoError(t, os.RemoveAll(tmpl))

	p, err := openBackend(dest, nil)
	require.NoError(t, err)
	assert.Equal(t, dest, p.Opened())
	assert.Equal(t, "Budget", p.Name())
	got, err := p.svc.Store().GetEntity(context.Background(), entity.Ref{ID: "DOC-1"})
	require.NoError(t, err)
	assert.Equal(t, "First", got.Properties["title"])
	require.NoError(t, p.Close())

	out := t.TempDir()
	_, err = ExportConfig(context.Background(), dest, out)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(out, "schema.yaml"))

	err = NewDocument(context.Background(), out, dest)
	require.ErrorContains(t, err, "already exists")
}

func TestNewDocumentFromTemplate_RefusesAndCleansUp(t *testing.T) {
	useTestDocumentsRoot(t)
	dir := t.TempDir()

	noSchema := t.TempDir()
	writeTestFile(t, noSchema, "app.yaml", testDataEntry)
	dest := filepath.Join(dir, "A.rela")
	require.ErrorContains(t, NewDocument(context.Background(), noSchema, dest), "no schema.yaml")
	assert.NoFileExists(t, dest)

	badData := t.TempDir()
	writeTestFile(t, badData, "schema.yaml", testSchema)
	writeTestFile(t, badData, "entities/docs/DOC-1.md", "---\nid: [DOC-1\n---\n")
	dest = filepath.Join(dir, "B.rela")
	require.Error(t, NewDocument(context.Background(), badData, dest))
	assert.NoFileExists(t, dest, "a failed creation leaves no half-made document")
}

// A document with no app.yaml is set up inside the document, so the
// generated config travels with it.
func TestDocument_SetupStoresConfigInside(t *testing.T) {
	useTestDocumentsRoot(t)
	tmpl := t.TempDir()
	writeTestFile(t, tmpl, "schema.yaml", testSchema)
	dir := t.TempDir()
	dest := filepath.Join(dir, "Notes.rela")
	require.NoError(t, NewDocument(context.Background(), tmpl, dest))

	p, err := openBackend(dest, nil)
	require.NoError(t, err)
	require.True(t, p.NeedsSetup())
	require.NoError(t, p.WriteSetup(context.Background(), "Notes"))
	reopened := openTest(t, dest)
	require.False(t, reopened.NeedsSetup())
	assert.Equal(t, "Notes", reopened.Name())
	assert.NoFileExists(t, filepath.Join(dir, "app.yaml"))
}

// TestRenameOldConfig_Document pins that a document storing the old config
// name is refused with an error the desktop can recognize, and opens once
// RenameOldConfig renamed the stored file.
func TestRenameOldConfig_Document(t *testing.T) {
	useTestDocumentsRoot(t)
	ctx := context.Background()
	tmpl := t.TempDir()
	writeTestFile(t, tmpl, "schema.yaml", testSchema)
	dest := filepath.Join(t.TempDir(), "Old.rela")
	require.NoError(t, NewDocument(ctx, tmpl, dest))
	require.NoError(t, storeDocumentConfig(ctx, dest, "data-entry.yaml", []byte(testDataEntry)))

	_, err := openBackend(dest, nil)
	require.Error(t, err)
	assert.True(t, IsOldConfigInDatabase(err), "err = %v", err)

	renamed, err := RenameOldConfig(ctx, dest)
	require.NoError(t, err)
	assert.True(t, renamed)

	p, err := openBackend(dest, nil)
	require.NoError(t, err)
	assert.False(t, p.NeedsSetup())
	require.NoError(t, p.Close())

	renamed, err = RenameOldConfig(ctx, dest)
	require.NoError(t, err)
	assert.False(t, renamed, "nothing left to rename")
}

// TestRenameOldConfig_Folder pins the folder cases: no database means
// nothing to rename, an old name on disk is refused with its own error, and
// a database that stores the old name is renamed.
func TestRenameOldConfig_Folder(t *testing.T) {
	useTestDocumentsRoot(t)
	ctx := context.Background()

	root := t.TempDir()
	writeTestFile(t, root, "schema.yaml", testSchema)
	renamed, err := RenameOldConfig(ctx, root)
	require.NoError(t, err)
	assert.False(t, renamed, "no database")

	writeTestFile(t, root, "data-entry.yaml", testDataEntry)
	_, err = openBackend(root, nil)
	require.Error(t, err)
	assert.False(t, IsOldConfigInDatabase(err), "a file on disk is renamed on disk")
	renamed, err = RenameOldConfig(ctx, root)
	assert.False(t, renamed)
	require.ErrorIs(t, err, config.ErrRenamedFile)
	require.NotErrorIs(t, err, config.ErrRenamedStored)

	db := t.TempDir()
	writeTestFile(t, db, "schema.yaml", testSchema)
	writeTestFile(t, db, "app.yaml", testDataEntry)
	p, err := openBackend(db, nil)
	require.NoError(t, err)
	require.NoError(t, p.Close())
	_, paths, err := localproject.DiscoverProject(db)
	require.NoError(t, err)
	require.NoError(t, appbuild.PutProjectConfigFile(ctx, paths, "data-entry.yaml", []byte(testDataEntry)))
	renamed, err = RenameOldConfig(ctx, db)
	require.NoError(t, err)
	assert.True(t, renamed, "the stored old name is renamed")
}

// TestRenameOldConfig_InUse pins that a document open elsewhere is refused.
func TestRenameOldConfig_InUse(t *testing.T) {
	ctx := context.Background()
	dest := t.TempDir() + "/Notes.rela"
	require.NoError(t, NewDocument(ctx, newProject(t, true), dest))
	l := openLocal(t, dest)
	_, err := RenameOldConfig(ctx, dest)
	require.ErrorIs(t, err, localproject.ErrInUse)
	require.NoError(t, l.Close())
}

func TestPreviewDocument(t *testing.T) {
	useTestDocumentsRoot(t)
	src, fixtures := t.TempDir(), t.TempDir()
	writeTestFile(t, src, "schema.yaml", testSchema)
	writeTestFile(t, src, "app.yaml", testDataEntry+"\ncommands:\n  secret: {script: secret.lua}\n")
	writeTestFile(t, src, "scripts/secret.lua", "error('should never run')")
	writeTestFile(t, src, "entities/docs/DOC-2.md", "---\nid: DOC-2\ntype: doc\ntitle: Private\n---\n")
	writeTestFile(t, fixtures, "entities/docs/DOC-1.md", "---\nid: DOC-1\ntype: doc\ntitle: Example\n---\n")
	path := filepath.Join(t.TempDir(), "Test & #1.rela")
	meta := relaapp.Preview{PR: 3, Commit: "abc"}
	require.NoError(t, NewPreview(t.Context(), src, fixtures, path, meta))
	info, err := relaapp.InspectProject(t.Context(), path)
	require.NoError(t, err)
	require.Equal(t, &meta, info.Preview)
	require.NotContains(t, string(info.App), "secret")
	require.NoError(t, relaapp.PrepareProcess())
	copyProject, err := relaapp.OpenLocal(t.Context(), Opener{}, path, relaapp.WithPreview(info))
	require.NoError(t, err)
	_, err = copyProject.VersionByTag(t.Context(), "DOC-1", "sync/test")
	require.Error(t, err)
	require.Error(t, copyProject.TagCurrent(t.Context(), "DOC-1", "sync/test", nil))
	copyPath := copyProject.Opened()
	require.NotEqual(t, path, copyPath)
	require.NoError(t, copyProject.Close())
	require.NoFileExists(t, copyPath)
	p, err := openBackend(path, nil)
	require.NoError(t, err)
	_, err = p.StartBackground(t.Context())
	require.Error(t, err)
	_, err = p.svc.Store().GetEntity(t.Context(), entity.Ref{ID: "DOC-1"})
	require.NoError(t, err)
	_, err = p.svc.Store().GetEntity(t.Context(), entity.Ref{ID: "DOC-2"})
	require.Error(t, err)
	require.NoError(t, p.Close())
	require.NoError(t, storeDocumentConfig(t.Context(), path, "schedules.yaml", []byte("jobs: []")))
	_, err = relaapp.InspectProject(t.Context(), path)
	require.Error(t, err)
}
