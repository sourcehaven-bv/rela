package fsstore_test

import (
	"bytes"
	"context"
	"io"
	"maps"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/fsstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

// defaultTestSchemas covers the entity types used across fsstore_test
// files. fsstore.New rejects an empty Schemas map and refuses writes of
// undeclared types, so every test that constructs a store needs its types
// here. The conformance harness's types come from storetest.EntityTypes,
// so a new harness test cannot drift from this map; a type only fsstore's
// own tests use goes in fsstoreTestSchemas.
var defaultTestSchemas = buildTestSchemas()

// fsstoreTestSchemas are the types fsstore's own tests use, with the
// property order those tests check.
var fsstoreTestSchemas = map[string]store.EntityTypeSchema{
	"requirement": {Plural: "requirements", PropertyOrder: []string{"title", "status", "description"}},
	"solution":    {Plural: "solutions", PropertyOrder: []string{"title", "status"}},
	"artifact":    {Plural: "artifacts", PropertyOrder: []string{"title", "status"}},
	"document":    {Plural: "documents", PropertyOrder: []string{"title"}},
	"thing":       {Plural: "things", PropertyOrder: []string{"title"}},
	"ticket":      {Plural: "tickets", PropertyOrder: []string{"title", "status"}},
	"decision":    {Plural: "decisions", PropertyOrder: []string{"title", "status"}},
	"feature":     {Plural: "features", PropertyOrder: []string{"title"}},
}

func buildTestSchemas() map[string]store.EntityTypeSchema {
	out := make(map[string]store.EntityTypeSchema)
	for _, typ := range storetest.EntityTypes() {
		out[typ] = store.EntityTypeSchema{Plural: typ + "s"}
	}
	maps.Copy(out, fsstoreTestSchemas)
	return out
}

// newConfig builds an fsstore Config for the given in-memory FS
// rooted at "/". Shared across fsstore_test files. Pre-populates
// Schemas with the common test entity types.
func newConfig(fs *storage.MemFS) fsstore.Config {
	rooted, err := rooted.New(fs, "/")
	if err != nil {
		panic(err)
	}
	return fsstore.Config{
		FS:             fs,
		Rooted:         rooted,
		EntitiesKey:    "entities",
		RelationsKey:   "relations",
		AttachmentsKey: "attachments",
		CacheKey:       ".rela",
		Schemas:        defaultTestSchemas,
	}
}

func openStore(t *testing.T, fs *storage.MemFS) *fsstore.FSStore {
	t.Helper()
	s, err := fsstore.New(newConfig(fs))
	require.NoError(t, err)
	return s
}

func TestPersistence_EntitiesSurviveReopen(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	// Create entities in the first store instance.
	s1 := openStore(t, fs)
	e := entity.New("REQ-1", "requirement")
	e.Properties["title"] = "First requirement"
	e.Properties["status"] = "open"
	e.Content = "Some body text."
	require.NoError(t, s1.CreateEntity(ctx, e))
	require.NoError(t, s1.Close())

	// Reopen — entity must be there with all fields intact.
	s2 := openStore(t, fs)
	defer s2.Close()

	got, err := s2.GetEntity(ctx, entity.Ref{ID: "REQ-1"})
	require.NoError(t, err)
	assert.Equal(t, "REQ-1", got.ID)
	assert.Equal(t, "requirement", got.Type)
	assert.Equal(t, "First requirement", got.Properties["title"])
	assert.Equal(t, "open", got.Properties["status"])
	assert.Equal(t, "Some body text.", strings.TrimSpace(got.Content))

	count, err := s2.CountEntities(ctx, store.EntityQuery{Faces: store.InWorld(store.TrivialScope())})
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

// A type change relocates the entity file; the file at the old type's path
// must be removed or it resurrects the stale record on reopen (TKT-0C57FS
// amendment A3 — the data-migration rename_entity_type step relies on this).
func TestPersistence_TypeChangeLeavesNoOrphanFile(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, fs)
	e := entity.New("REQ-1", "requirement")
	e.Properties["title"] = "moves type"
	require.NoError(t, s1.CreateEntity(ctx, e))

	moved := entity.New("REQ-1", "artifact")
	moved.Properties["title"] = "moves type"
	require.NoError(t, s1.UpdateEntity(ctx, moved))
	require.NoError(t, s1.Close())

	// The discriminating assertion is the file layout itself: which record
	// wins a reload depends on directory scan order (and on a real
	// filesystem the STALE one can win), so the orphan must not exist at
	// all.
	if _, err := fs.Stat("/entities/requirements/REQ-1.md"); err == nil {
		t.Fatalf("old file entities/requirements/REQ-1.md still exists after type change — it would resurrect the stale record on reload")
	}
	if _, err := fs.Stat("/entities/artifacts/REQ-1.md"); err != nil {
		t.Fatalf("entity file missing at the new type's path: %v", err)
	}

	s2 := openStore(t, fs)
	defer s2.Close()

	got, err := s2.GetEntity(ctx, entity.Ref{ID: "REQ-1"})
	require.NoError(t, err)
	assert.Equal(t, "artifact", got.Type, "type change lost on reopen")

	count, err := s2.CountEntities(ctx, store.EntityQuery{Faces: store.InWorld(store.TrivialScope())})
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestPersistence_RelationsSurviveReopen(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, fs)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("REQ-1", "requirement")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("SOL-1", "solution")))
	_, err := s1.CreateRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-1"}, &store.RelationData{
		Content: "This solution implements the requirement.",
	})
	require.NoError(t, err)
	require.NoError(t, s1.Close())

	s2 := openStore(t, fs)
	defer s2.Close()

	rel, err := s2.GetRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-1"})
	require.NoError(t, err)
	assert.Equal(t, "SOL-1", rel.From)
	assert.Equal(t, "implements", rel.Type)
	assert.Equal(t, "REQ-1", rel.To)
	assert.Contains(t, rel.Content, "implements the requirement")
}

func TestPersistence_AttachmentsSurviveReopen(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, fs)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("DOC-1", "document")))
	require.NoError(t, s1.AttachFamilyFile(ctx, "DOC-1", "diagram", "arch.png", bytes.NewReader([]byte("PNG-DATA"))))
	// A file literally named "*.new" must survive the reopen — the index
	// loader must not mistake it for an interrupted-write temp file
	// (RR-BN2MDO).
	require.NoError(t, s1.AttachFamilyFile(ctx, "DOC-1", "diagram", "notes.new", bytes.NewReader([]byte("NEW-DATA"))))
	require.NoError(t, s1.Close())

	s2 := openStore(t, fs)
	defer s2.Close()

	rc, err := s2.ReadFamilyAttachment(ctx, "DOC-1", "diagram", "arch.png")
	require.NoError(t, err)
	data, _ := io.ReadAll(rc)
	rc.Close()
	assert.Equal(t, "PNG-DATA", string(data))

	rcNew, err := s2.ReadFamilyAttachment(ctx, "DOC-1", "diagram", "notes.new")
	require.NoError(t, err, `a "*.new"-named attachment must survive a store reopen`)
	dataNew, _ := io.ReadAll(rcNew)
	rcNew.Close()
	assert.Equal(t, "NEW-DATA", string(dataNew))
}

func TestPersistence_ExternalEntityModification(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	// Create an entity via the store.
	s1 := openStore(t, fs)
	e := entity.New("REQ-1", "requirement")
	e.Properties["status"] = "draft"
	require.NoError(t, s1.CreateEntity(ctx, e))
	require.NoError(t, s1.Close())

	// Modify the file directly on the filesystem (simulating external edit).
	path := "/entities/requirements/REQ-1.md"
	require.NoError(t, fs.WriteFile(path, []byte(`---
id: REQ-1
type: requirement
status: approved
title: Externally added title
---

Updated body.
`), 0644))

	// Reopen — the store should pick up the modified content.
	s2 := openStore(t, fs)
	defer s2.Close()

	got, err := s2.GetEntity(ctx, entity.Ref{ID: "REQ-1"})
	require.NoError(t, err)
	assert.Equal(t, "approved", got.Properties["status"])
	assert.Equal(t, "Externally added title", got.Properties["title"])
	assert.Equal(t, "Updated body.", strings.TrimSpace(got.Content))
}

func TestPersistence_ExternalEntityAdded(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	// Start with an empty store.
	s1 := openStore(t, fs)
	require.NoError(t, s1.Close())

	// Write a brand-new entity file directly.
	require.NoError(t, fs.MkdirAll("/entities/decisions", 0755))
	require.NoError(t, fs.WriteFile("/entities/decisions/DEC-1.md", []byte(`---
id: DEC-1
type: decision
status: accepted
title: Use Go
---

We decided to use Go.
`), 0644))

	s2 := openStore(t, fs)
	defer s2.Close()

	got, err := s2.GetEntity(ctx, entity.Ref{ID: "DEC-1"})
	require.NoError(t, err)
	assert.Equal(t, "decision", got.Type)
	assert.Equal(t, "accepted", got.Properties["status"])

	count, err := s2.CountEntities(ctx, store.EntityQuery{Faces: store.InWorld(store.TrivialScope())})
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestPersistence_ExternalRelationAdded(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	// Create two entities.
	s1 := openStore(t, fs)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("A-1", "artifact")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("A-2", "artifact")))
	require.NoError(t, s1.Close())

	// Write a relation file directly.
	require.NoError(t, fs.MkdirAll("/relations", 0755))
	require.NoError(t, fs.WriteFile("/relations/A-1--depends-on--A-2.md", []byte(`---
from: A-1
relation: depends-on
to: A-2
---

Externally created relation.
`), 0644))

	s2 := openStore(t, fs)
	defer s2.Close()

	rel, err := s2.GetRelation(ctx, entity.RelationKey{From: "A-1", Type: "depends-on", To: "A-2"})
	require.NoError(t, err)
	assert.Equal(t, "A-1", rel.From)
	assert.Equal(t, "depends-on", rel.Type)
	assert.Equal(t, "A-2", rel.To)
	assert.Contains(t, rel.Content, "Externally created")
}

func TestPersistence_ExternalEntityDeleted(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, fs)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("DEL-1", "thing")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("DEL-2", "thing")))
	require.NoError(t, s1.Close())

	// Remove one entity file externally.
	require.NoError(t, fs.Remove("/entities/things/DEL-1.md"))

	s2 := openStore(t, fs)
	defer s2.Close()

	_, err := s2.GetEntity(ctx, entity.Ref{ID: "DEL-1"})
	require.ErrorIs(t, err, store.ErrNotFound)

	count, err := s2.CountEntities(ctx, store.EntityQuery{Faces: store.InWorld(store.TrivialScope())})
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestPersistence_UpdateSurvivedReopen(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, fs)
	e := entity.New("REQ-1", "requirement")
	e.Properties["status"] = "draft"
	require.NoError(t, s1.CreateEntity(ctx, e))

	// Update via the store.
	e.Properties["status"] = "approved"
	e.Content = "Approved content."
	require.NoError(t, s1.UpdateEntity(ctx, e))
	require.NoError(t, s1.Close())

	s2 := openStore(t, fs)
	defer s2.Close()

	got, err := s2.GetEntity(ctx, entity.Ref{ID: "REQ-1"})
	require.NoError(t, err)
	assert.Equal(t, "approved", got.Properties["status"])
	assert.Equal(t, "Approved content.", strings.TrimSpace(got.Content))
}

func TestPersistence_DeleteSurvivedReopen(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, fs)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("REQ-1", "requirement")))
	_, err := s1.DeleteFamily(ctx, "REQ-1", false)
	require.NoError(t, err)
	require.NoError(t, s1.Close())

	s2 := openStore(t, fs)
	defer s2.Close()

	_, err = s2.GetEntity(ctx, entity.Ref{ID: "REQ-1"})
	require.ErrorIs(t, err, store.ErrNotFound)

	count, err := s2.CountEntities(ctx, store.EntityQuery{Faces: store.InWorld(store.TrivialScope())})
	require.NoError(t, err)
	assert.Equal(t, 0, count)
}

func TestPersistence_RenameSurvivedReopen(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, fs)
	e := entity.New("REQ-OLD", "requirement")
	e.Properties["title"] = "Keep this"
	require.NoError(t, s1.CreateEntity(ctx, e))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("SOL-1", "solution")))
	_, err := s1.CreateRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-OLD"}, nil)
	require.NoError(t, err)

	_, err = s1.RenameFamily(ctx, "REQ-OLD", "REQ-NEW")
	require.NoError(t, err)
	require.NoError(t, s1.Close())

	s2 := openStore(t, fs)
	defer s2.Close()

	// Old ID is gone.
	_, err = s2.GetEntity(ctx, entity.Ref{ID: "REQ-OLD"})
	require.ErrorIs(t, err, store.ErrNotFound)

	// New ID exists with same properties.
	got, err := s2.GetEntity(ctx, entity.Ref{ID: "REQ-NEW"})
	require.NoError(t, err)
	assert.Equal(t, "Keep this", got.Properties["title"])

	// Relation updated to new ID.
	rel, err := s2.GetRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-NEW"})
	require.NoError(t, err)
	assert.Equal(t, "REQ-NEW", rel.To)
}

// TestPersistence_AttachmentHashAfterReopen: a file present when the store
// opens has no hash in the index (opening only stats); the first list
// hashes it. A file changed on disk behind the store reports the hash of
// its new bytes (TKT-1TS55R).
func TestPersistence_AttachmentHashAfterReopen(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, fs)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("DOC-1", "document")))
	require.NoError(t, s1.AttachFamilyFile(ctx, "DOC-1", "spec", "a.txt", strings.NewReader("abc")))
	require.NoError(t, s1.Close())

	s2 := openStore(t, fs)
	defer s2.Close()
	hash := func() (string, int64) {
		t.Helper()
		infos, err := s2.ListFamilyAttachments(ctx, "DOC-1")
		require.NoError(t, err)
		require.Len(t, infos, 1)
		return infos[0].SHA256, infos[0].Size
	}
	sum, size := hash()
	assert.Equal(t, store.HashAttachment([]byte("abc")), sum)
	assert.Equal(t, int64(3), size)

	require.NoError(t, fs.WriteFileExternal("/attachments/DOC-1/spec/a.txt", []byte("abcdef"), 0o644))
	sum, size = hash()
	assert.Equal(t, store.HashAttachment([]byte("abcdef")), sum, "a file changed on disk is hashed again")
	assert.Equal(t, int64(6), size)
}
