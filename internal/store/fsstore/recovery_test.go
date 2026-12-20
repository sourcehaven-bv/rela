package fsstore_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/search"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/fsstore"
)

// TestDeleteEntity_RelationRemoveError_FailsSecure pins issue #888: when a
// relation file cannot be removed during a cascade delete, the store must
// abort with an error and NOT delete the entity — never leaving an entity
// removed while one of its relations is orphaned.
func TestDeleteEntity_RelationRemoveError_FailsSecure(t *testing.T) {
	mem := storage.NewMemFS()
	ctx := context.Background()

	// Seed an entity with a relation through a normal store.
	s1 := openStore(t, mem)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("REQ-1", "requirement")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("SOL-1", "solution")))
	_, err := s1.CreateRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-1"}, nil)
	require.NoError(t, err)
	require.NoError(t, s1.Close())

	// Reopen with an FS that fails to remove relation files.
	errFS := storage.NewErrorFS(mem)
	errFS.RemoveError = errors.New("simulated I/O failure")
	errFS.RemoveErrorOn = func(path string) bool { return strings.Contains(path, "/relations/") }
	rooted, err := rooted.New(errFS, "/")
	require.NoError(t, err)
	cfg := newConfig(mem)
	cfg.FS = errFS
	cfg.Rooted = rooted
	s2, err := fsstore.New(cfg)
	require.NoError(t, err)
	defer s2.Close()

	// Cascade delete must fail (the relation file can't be removed)...
	_, err = s2.DeleteFamily(ctx, "REQ-1", true)
	require.Error(t, err)

	// ...and the entity must still exist — not orphaned behind a deleted
	// entity. The relation is still present too.
	_, err = s2.GetEntity(ctx, entity.Ref{ID: "REQ-1"})
	require.NoError(t, err, "entity must survive a failed cascade delete")
	_, err = s2.GetRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-1"})
	require.NoError(t, err, "relation must survive a failed cascade delete")
}

// TestDeleteEntity_PartialCascade_ReportsWhatWasRemoved pins issue #929, the
// residual edge case #888's fail-secure ordering left behind: when a cascade
// aborts partway, the relation files already off disk STAY off disk (fsstore's
// Tx is a write mutex with no rollback), so the store must report them.
//
// Without this the caller's audit loop reads a nil result and the log denies a
// deletion that really happened.
//
// The failure is injected on the SECOND relation specifically, so the assertion
// distinguishes "reports what it removed" from "reports everything" and from
// "reports nothing".
func TestDeleteEntity_PartialCascade_ReportsWhatWasRemoved(t *testing.T) {
	mem := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, mem)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("REQ-1", "requirement")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("SOL-1", "solution")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("SOL-2", "solution")))
	for _, from := range []string{"SOL-1", "SOL-2"} {
		_, err := s1.CreateRelation(ctx, entity.RelationKey{From: from, Type: "implements", To: "REQ-1"}, nil)
		require.NoError(t, err)
	}
	require.NoError(t, s1.Close())

	// Fail on SOL-2's relation file only. Relations are visited in index
	// order, so SOL-1's is removed first and SOL-2's aborts the loop.
	errFS := storage.NewErrorFS(mem)
	errFS.RemoveError = errors.New("simulated I/O failure")
	errFS.RemoveErrorOn = func(path string) bool {
		return strings.Contains(path, "/relations/") && strings.Contains(path, "SOL-2")
	}
	rooted, err := rooted.New(errFS, "/")
	require.NoError(t, err)
	cfg := newConfig(mem)
	cfg.FS = errFS
	cfg.Rooted = rooted
	s2, err := fsstore.New(cfg)
	require.NoError(t, err)
	defer func() { require.NoError(t, s2.Close()) }()

	res, err := s2.DeleteFamily(ctx, "REQ-1", true)
	require.Error(t, err, "the cascade must still fail")

	// The partial result names exactly the relation that came off disk.
	require.NotNil(t, res, "a partial cascade must report what it removed")
	require.Len(t, res.DeletedRelations, 1,
		"want only the relation actually removed, not all of them and not none")
	assert.Equal(t, "SOL-1", res.DeletedRelations[0].From)
	assert.Empty(t, res.DeletedEntities,
		"the entity survived, so claiming it was deleted would be the opposite error")

	// Reality check: the removal really did stick, and the rest survived.
	_, err = s2.GetRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-1"})
	require.Error(t, err, "SOL-1's relation file was removed and stays removed")
	_, err = s2.GetRelation(ctx, entity.RelationKey{From: "SOL-2", Type: "implements", To: "REQ-1"})
	require.NoError(t, err, "SOL-2's relation must survive")
	_, err = s2.GetEntity(ctx, entity.Ref{ID: "REQ-1"})
	require.NoError(t, err, "the entity must survive a failed cascade delete")
}

// TestDeleteEntity_PartialCascade_FirstRelationFails covers the boundary: when
// the FIRST relation fails, nothing was removed, so the result must name no
// relations. A caller auditing from it must emit nothing (issue #929).
func TestDeleteEntity_PartialCascade_FirstRelationFails(t *testing.T) {
	mem := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, mem)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("REQ-1", "requirement")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("SOL-1", "solution")))
	_, err := s1.CreateRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-1"}, nil)
	require.NoError(t, err)
	require.NoError(t, s1.Close())

	errFS := storage.NewErrorFS(mem)
	errFS.RemoveError = errors.New("simulated I/O failure")
	errFS.RemoveErrorOn = func(path string) bool { return strings.Contains(path, "/relations/") }
	rooted, err := rooted.New(errFS, "/")
	require.NoError(t, err)
	cfg := newConfig(mem)
	cfg.FS = errFS
	cfg.Rooted = rooted
	s2, err := fsstore.New(cfg)
	require.NoError(t, err)
	defer func() { require.NoError(t, s2.Close()) }()

	res, err := s2.DeleteFamily(ctx, "REQ-1", true)
	require.Error(t, err)
	require.NotNil(t, res)
	assert.Empty(t, res.DeletedRelations, "nothing was removed, so nothing may be reported")
	assert.Empty(t, res.DeletedEntities)
}

// A last-face delete takes every incident edge, so a failure part-way leaves
// some relation files gone. Like DeleteFamily it reports those, drops them
// from the index, and keeps the face (RR-2466U1, TKT-A23L87).
func TestDeleteFace_LastFacePartialCascade_ReportsWhatWasRemoved(t *testing.T) {
	mem := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, mem)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("REQ-1", "requirement")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("SOL-1", "solution")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("SOL-2", "solution")))
	for _, from := range []string{"SOL-1", "SOL-2"} {
		_, err := s1.CreateRelation(ctx, entity.RelationKey{From: from, Type: "implements", To: "REQ-1"}, nil)
		require.NoError(t, err)
	}
	require.NoError(t, s1.Close())

	errFS := storage.NewErrorFS(mem)
	errFS.RemoveError = errors.New("simulated I/O failure")
	errFS.RemoveErrorOn = func(path string) bool {
		return strings.Contains(path, "/relations/") && strings.Contains(path, "SOL-2")
	}
	rooted, err := rooted.New(errFS, "/")
	require.NoError(t, err)
	cfg := newConfig(mem)
	cfg.FS = errFS
	cfg.Rooted = rooted
	s2, err := fsstore.New(cfg)
	require.NoError(t, err)
	defer func() { require.NoError(t, s2.Close()) }()

	res, err := s2.DeleteFace(ctx, entity.Ref{ID: "REQ-1"})
	require.Error(t, err)
	require.NotNil(t, res)
	require.Len(t, res.DeletedRelations, 1)
	assert.Equal(t, "SOL-1", res.DeletedRelations[0].From)
	assert.Empty(t, res.DeletedEntities)

	_, err = s2.GetRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-1"})
	require.Error(t, err, "the index must not list a removed relation")
	_, err = s2.GetRelation(ctx, entity.RelationKey{From: "SOL-2", Type: "implements", To: "REQ-1"})
	require.NoError(t, err)
	_, err = s2.GetEntity(ctx, entity.Ref{ID: "REQ-1"})
	require.NoError(t, err, "the face survives a failed delete")
}

// --- Crash mid-create: file on disk but index not updated ---

func TestRecovery_EntityFileWithoutIndex(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	// Start with empty store.
	s1 := openStore(t, fs)
	require.NoError(t, s1.Close())

	// Simulate crash after file written but before the in-memory index was updated
	// (equivalent to an externally created file). On reopen, directory scan picks it up.
	require.NoError(t, fs.MkdirAll("/entities/requirements", 0755))
	require.NoError(t, fs.WriteFile("/entities/requirements/REQ-1.md", []byte(`---
id: REQ-1
type: requirement
title: Orphaned entity
---
`), 0644))

	s2 := openStore(t, fs)
	defer s2.Close()

	got, err := s2.GetEntity(ctx, entity.Ref{ID: "REQ-1"})
	require.NoError(t, err)
	assert.Equal(t, "Orphaned entity", got.Properties["title"])
}

func TestRecovery_RelationFileWithoutIndex(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	// Create entities.
	s1 := openStore(t, fs)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("A-1", "artifact")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("A-2", "artifact")))
	require.NoError(t, s1.Close())

	// Simulate orphaned relation file (written but index not updated before crash).
	require.NoError(t, fs.MkdirAll("/relations", 0755))
	require.NoError(t, fs.WriteFile("/relations/A-1--depends--A-2.md", []byte(`---
from: A-1
relation: depends
to: A-2
---
`), 0644))

	s2 := openStore(t, fs)
	defer s2.Close()

	rel, err := s2.GetRelation(ctx, entity.RelationKey{From: "A-1", Type: "depends", To: "A-2"})
	require.NoError(t, err)
	assert.Equal(t, "A-1", rel.From)
}

// --- Crash mid-rename: both old and new entity files exist ---

func TestRecovery_PartialRename_BothFilesExist(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	// Create entity and relation.
	s1 := openStore(t, fs)
	e := entity.New("REQ-OLD", "requirement")
	e.Properties["title"] = "Important"
	require.NoError(t, s1.CreateEntity(ctx, e))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("SOL-1", "solution")))
	_, err := s1.CreateRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-OLD"}, nil)
	require.NoError(t, err)
	require.NoError(t, s1.Close())

	// Simulate crash mid-rename: new entity file written but old not yet deleted.
	require.NoError(t, fs.WriteFile("/entities/requirements/REQ-NEW.md", []byte(`---
id: REQ-NEW
type: requirement
title: Important
---
`), 0644))

	// Old relation file still references REQ-OLD. New relation file also written.
	require.NoError(t, fs.WriteFile("/relations/SOL-1--implements--REQ-NEW.md", []byte(`---
from: SOL-1
relation: implements
to: REQ-NEW
---
`), 0644))

	// Reopen — both old and new files exist. Store should index both.
	s2 := openStore(t, fs)
	defer s2.Close()

	// Both entities should be accessible (the store doesn't know about the rename).
	_, err = s2.GetEntity(ctx, entity.Ref{ID: "REQ-OLD"})
	require.NoError(t, err, "old entity should still be accessible")

	_, err = s2.GetEntity(ctx, entity.Ref{ID: "REQ-NEW"})
	require.NoError(t, err, "new entity should be accessible")

	// Both relation variants accessible.
	_, err = s2.GetRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-OLD"})
	require.NoError(t, err, "old relation should still exist")

	_, err = s2.GetRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-NEW"})
	require.NoError(t, err, "new relation should exist")
}

// --- Crash mid-cascade-delete: some relation files removed ---

func TestRecovery_PartialCascadeDelete(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	// Create entity with two relations.
	s1 := openStore(t, fs)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("REQ-1", "requirement")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("SOL-1", "solution")))
	require.NoError(t, s1.CreateEntity(ctx, entity.New("SOL-2", "solution")))
	_, err := s1.CreateRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-1"}, nil)
	require.NoError(t, err)
	_, err = s1.CreateRelation(ctx, entity.RelationKey{From: "SOL-2", Type: "implements", To: "REQ-1"}, nil)
	require.NoError(t, err)
	require.NoError(t, s1.Close())

	// Simulate crash mid-cascade-delete: entity file and one relation file removed,
	// but the other relation file still on disk.
	require.NoError(t, fs.Remove("/entities/requirements/REQ-1.md"))
	require.NoError(t, fs.Remove("/relations/SOL-1--implements--REQ-1.md"))
	// SOL-2--implements--REQ-1.md still exists (orphaned relation).

	// Reopen — entity is gone, remaining orphaned relation is still indexed.
	s2 := openStore(t, fs)
	defer s2.Close()

	_, err = s2.GetEntity(ctx, entity.Ref{ID: "REQ-1"})
	require.ErrorIs(t, err, store.ErrNotFound)

	// The surviving orphaned relation is still loadable.
	rel, err := s2.GetRelation(ctx, entity.RelationKey{From: "SOL-2", Type: "implements", To: "REQ-1"})
	require.NoError(t, err)
	assert.Equal(t, "REQ-1", rel.To)

	// The deleted relation is gone.
	_, err = s2.GetRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-1"})
	require.ErrorIs(t, err, store.ErrNotFound)
}

// --- Search index is rebuilt on restart ---

func TestRecovery_SearchIndexRebuilt(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	// Create entities.
	s1 := openStore(t, fs)
	e1 := entity.New("REQ-1", "requirement")
	e1.Properties["title"] = "Authentication flow"
	require.NoError(t, s1.CreateEntity(ctx, e1))

	e2 := entity.New("REQ-2", "requirement")
	e2.Properties["title"] = "Database migration"
	require.NoError(t, s1.CreateEntity(ctx, e2))
	require.NoError(t, s1.Close())

	// Reopen with a fresh store. Since observers are no longer populated
	// from disk by fsstore itself, feed the search index manually by
	// iterating the store's current entities.
	idx := search.NewLinearSearch()
	cfg := newConfig(fs)
	cfg.Observers = []store.EntityObserver{idx}
	s2, err := fsstore.New(cfg)
	require.NoError(t, err)
	defer s2.Close()

	for e, err := range s2.ListEntities(ctx, store.EntityQuery{Faces: store.InWorld(store.TrivialScope())}) {
		require.NoError(t, err)
		require.NoError(t, idx.EntityPut(e))
	}

	searcher := search.New(s2, idx)

	results := collectSearch(t, searcher, search.Query{Text: "authentication", World: store.TrivialScope()})
	require.Len(t, results, 1)
	assert.Equal(t, "REQ-1", results[0].ID)

	results = collectSearch(t, searcher, search.Query{Text: "migration", World: store.TrivialScope()})
	require.Len(t, results, 1)
	assert.Equal(t, "REQ-2", results[0].ID)
}

// --- File changed on disk between runs ---

func TestRecovery_ExternalEditBetweenRunsIsRead(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	// Create entity and close.
	s1 := openStore(t, fs)
	e := entity.New("T-1", "ticket")
	e.Properties["status"] = "open"
	require.NoError(t, s1.CreateEntity(ctx, e))
	require.NoError(t, s1.Close())

	// Simulate: the file changed on disk while no store was open.
	require.NoError(t, fs.WriteFile("/entities/tickets/T-1.md", []byte(`---
id: T-1
type: ticket
status: closed
---
`), 0644))

	// Reopen: the new content must be read.
	s2 := openStore(t, fs)
	defer s2.Close()

	got, err := s2.GetEntity(ctx, entity.Ref{ID: "T-1"})
	require.NoError(t, err)
	assert.Equal(t, "closed", got.Properties["status"])
}

// --- Attachment file exists but entity deleted ---

func TestRecovery_OrphanedAttachmentAfterEntityDelete(t *testing.T) {
	fs := storage.NewMemFS()
	ctx := context.Background()

	// Create entity with attachment.
	s1 := openStore(t, fs)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("DOC-1", "document")))
	require.NoError(t, s1.AttachFamilyFile(ctx, "DOC-1", "diagram", "arch.png",
		strings.NewReader("PNG-DATA")))
	require.NoError(t, s1.Close())

	// Simulate crash: entity file deleted but attachment directory remains.
	require.NoError(t, fs.Remove("/entities/documents/DOC-1.md"))

	// Reopen — entity is gone, attachment directory is orphaned.
	s2 := openStore(t, fs)
	defer s2.Close()

	_, err := s2.GetEntity(ctx, entity.Ref{ID: "DOC-1"})
	require.ErrorIs(t, err, store.ErrNotFound)

	// Attachment is still physically on disk (orphaned) but the store
	// loads attachment index from walking the directory, so it's indexed.
	// However, the entity doesn't exist, so operations should handle gracefully.
	_, err = s2.ListFamilyAttachments(ctx, "DOC-1")
	require.ErrorIs(t, err, store.ErrNotFound, "attachments for missing entity should return not found")
}

// helpers

func collectSearch(t *testing.T, searcher search.Searcher, q search.Query) []search.Hit {
	t.Helper()
	ctx := context.Background()
	results := make([]search.Hit, 0)
	for hit, err := range searcher.Search(ctx, q) {
		require.NoError(t, err)
		results = append(results, hit)
	}
	return results
}

// TestDeleteEntity_AttachmentDirFailure_StillSucceeds pins that a failure to
// remove the attachment directory does NOT fail the delete (TKT-A23L87).
//
// By that point the entity file and every relation file are already gone, so
// the delete has materially succeeded. Returning an error would tell the
// caller it failed and leave the audit log denying a deletion that happened —
// the exact failure mode #929 exists to remove, one layer down. An orphaned
// attachment directory is the lesser evil and `analyze` already reports those.
func TestDeleteEntity_AttachmentDirFailure_StillSucceeds(t *testing.T) {
	mem := storage.NewMemFS()
	ctx := context.Background()

	s1 := openStore(t, mem)
	require.NoError(t, s1.CreateEntity(ctx, entity.New("REQ-1", "requirement")))
	require.NoError(t, s1.AttachFamilyFile(ctx, "REQ-1", "spec", "a.txt", strings.NewReader("x")))
	require.NoError(t, s1.Close())

	// Fail only inside the attachment tree, so relations and the entity file
	// come off disk normally and the attachment cleanup is what breaks.
	errFS := storage.NewErrorFS(mem)
	errFS.RemoveError = errors.New("simulated I/O failure")
	errFS.RemoveErrorOn = func(p string) bool { return strings.Contains(p, "/attachments/") }
	rooted, err := rooted.New(errFS, "/")
	require.NoError(t, err)
	cfg := newConfig(mem)
	cfg.FS = errFS
	cfg.Rooted = rooted
	s2, err := fsstore.New(cfg)
	require.NoError(t, err)
	defer func() { require.NoError(t, s2.Close()) }()

	res, err := s2.DeleteFamily(ctx, "REQ-1", true)
	require.NoError(t, err, "attachment cleanup failure must not fail the delete")
	require.NotNil(t, res)
	require.Len(t, res.DeletedEntities, 1,
		"the entity was removed, so it must be reported — anything else is the under-reporting #929 fixes")

	_, err = s2.GetEntity(ctx, entity.Ref{ID: "REQ-1"})
	require.Error(t, err, "the entity really is gone")
}
