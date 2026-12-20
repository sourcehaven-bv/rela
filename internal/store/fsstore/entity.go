package fsstore

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/storeutil"
)

// --- EntityReader ---

func (s *FSStore) GetEntity(_ context.Context, ref entity.Ref) (*entity.Entity, error) {
	if !storeutil.Addressable(ref) {
		return nil, store.ErrNotFound
	}
	key := stateKey(ref.ID, ref.Face)
	s.mu.RLock()
	meta, ok := s.entities[key]
	s.mu.RUnlock()

	if !ok {
		return nil, store.ErrNotFound
	}
	return s.loadEntityMeta(meta)
}

func (s *FSStore) ListEntities(_ context.Context, q store.EntityQuery) iter.Seq2[*entity.Entity, error] {
	if err := storeutil.ValidateEntityQuery(q); err != nil {
		return func(yield func(*entity.Entity, error) bool) { yield(nil, err) }
	}
	s.mu.RLock()
	idSet := entityIDSet(q.IDs)

	// Collect matching metas from index.
	matches := make([]entityMeta, 0)
	for _, key := range s.entityOrder {
		if !matchEntityQuery(s.entities[key], q, idSet) {
			continue
		}
		matches = append(matches, s.entities[key])
	}
	s.mu.RUnlock()

	matches = keepPrimes(storeutil.RankingWorld(q), matches)

	return func(yield func(*entity.Entity, error) bool) {
		for _, m := range matches {
			e, err := s.loadEntityMeta(m)
			if err != nil {
				if !yield(nil, err) {
					return
				}
				continue
			}
			if !yield(e, nil) {
				return
			}
		}
	}
}

func (s *FSStore) ListEntitiesPage(_ context.Context, q store.EntityQuery) (store.Page[*entity.Entity], error) {
	if err := storeutil.ValidateEntityQuery(q); err != nil {
		return store.Page[*entity.Entity]{}, err
	}
	cursorKey, err := storeutil.DecodeCursor(q.Cursor)
	if err != nil {
		return store.Page[*entity.Entity]{}, err
	}

	s.mu.RLock()
	idSet := entityIDSet(q.IDs)
	matches := func(id string) bool { return matchEntityQuery(s.entities[id], q, idSet) }

	var keys storeutil.PageKeys
	if storeutil.RankingWorld(q).IsTrivial() {
		keys = storeutil.PaginateSortedKeysFunc(
			s.entityOrder, cursorKey, q.Limit, matches, storeutil.CompareStateKeys)
	} else {
		// The world path buffers ONE family at a time and counts PRIMES
		// against the limit — see storeutil.PaginateWorldPrimes.
		keys = storeutil.PaginateWorldPrimes(
			s.entityOrder, cursorKey, q.Limit, storeutil.RankingWorld(q), matches,
			func(key string) (storeutil.WorldCandidate, bool) {
				m, ok := s.entities[key]
				if !ok {
					return storeutil.WorldCandidate{}, false
				}
				return storeutil.WorldCandidate{ID: m.ID, Type: m.Type, Face: m.Face}, true
			})
	}

	// Capture metas while still holding the lock — loading needs the
	// type and face and we must not do I/O under the lock.
	pairs := make([]entityMeta, 0, len(keys.Keys))
	for _, key := range keys.Keys {
		if meta, ok := s.entities[key]; ok {
			pairs = append(pairs, meta)
		}
	}
	s.mu.RUnlock()

	items := make([]*entity.Entity, 0, len(pairs))
	for _, p := range pairs {
		e, err := s.loadEntityMeta(p)
		if err != nil {
			return store.Page[*entity.Entity]{}, err
		}
		items = append(items, e)
	}
	return store.Page[*entity.Entity]{Items: items, NextCursor: keys.NextCursor}, nil
}

// entityIDSet builds the ID-lookup set used by ListEntities and its page
// variant. Returns nil when ids is empty so callers can test with len().
func entityIDSet(ids []string) map[string]bool {
	if len(ids) == 0 {
		return nil
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

// matchEntityQuery adapts this backend's index metadata to the shared
// rule in storeutil. The rule itself must not live here: memstore
// applies the identical filter, and the two byte-similar copies this
// replaced are exactly the drift storetest exists to catch.
func matchEntityQuery(m entityMeta, q store.EntityQuery, idSet map[string]bool) bool {
	return storeutil.MatchEntityQuery(m.Type, m.ID, m.Face, q, idSet)
}

func (s *FSStore) CountEntities(_ context.Context, q store.EntityQuery) (int, error) {
	if err := storeutil.ValidateEntityQuery(q); err != nil {
		return 0, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	idSet := entityIDSet(q.IDs)

	// The default world resolves every row to itself, so counting needs
	// no buffer — and this is the common path for a project that never
	// declares a face, which must stay allocation-free.
	if storeutil.RankingWorld(q).IsTrivial() {
		n := 0
		for _, meta := range s.entities {
			if matchEntityQuery(meta, q, idSet) {
				n++
			}
		}
		return n, nil
	}

	matches := make([]entityMeta, 0)
	for _, meta := range s.entities {
		if matchEntityQuery(meta, q, idSet) {
			matches = append(matches, meta)
		}
	}
	// Counts must be world-scoped, not raw: an unscoped tally tells a
	// published-world surface how many unpublished drafts exist.
	return len(keepPrimes(storeutil.RankingWorld(q), matches)), nil
}

// keepPrimes resolves a world over matched index metadata, returning
// only each entity's prime. A no-op for the default world.
func keepPrimes(w store.WorldScope, metas []entityMeta) []entityMeta {
	if w.IsTrivial() || len(metas) == 0 {
		return metas
	}
	cands := make([]storeutil.WorldCandidate, len(metas))
	for i, m := range metas {
		cands[i] = storeutil.WorldCandidate{ID: m.ID, Type: m.Type, Face: m.Face}
	}
	primes := storeutil.WorldPrimes(w, cands)
	kept := make([]entityMeta, 0, len(primes))
	for _, m := range metas {
		if p, ok := primes[m.ID]; ok && p == m.Face {
			kept = append(kept, m)
		}
	}
	return kept
}

// IDTakenFolded implements store.FoldedIDReader with the same scans create
// and rename use (idTaken, markedTaken). It scans the in-memory index.
func (s *FSStore) IDTakenFolded(_ context.Context, id, except string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return idTaken(s.entities, id, except) || markedTaken(s, id, except), nil
}

// StoredSpellings implements store.FoldedIDReader. It scans the in-memory index.
func (s *FSStore) StoredSpellings(_ context.Context, ids []string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return storeutil.Spellings(ids, func(yield func(string) bool) {
		for _, meta := range s.entities {
			if !yield(meta.ID) {
				return
			}
		}
		for id := range s.marked {
			if !yield(id) {
				return
			}
		}
	}), nil
}

func (s *FSStore) HighestID(_ context.Context, prefix string) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	highest := 0
	consider := func(id string) {
		if n, ok := entity.SequentialNumber(id, prefix); ok && n > highest {
			highest = n
		}
	}
	// Every face is scanned. States share their family's number, so
	// seeing a family more than once is harmless — max is idempotent —
	// while skipping non-default faces made a faced type invisible to
	// the generator entirely (BUG-HC6I2T).
	for _, meta := range s.entities {
		consider(meta.ID)
	}
	// A soft-deleted id still counts: it may yet come back.
	for id := range s.marked {
		consider(id)
	}
	return highest, nil
}

// --- EntityWriter ---

// idTaken reports whether any key of index case-folds to the same identity as
// id. except is skipped so a rename can ask "does any OTHER entity claim this
// identity?" without self-colliding.
//
// Scans the existing index on each call rather than maintaining a second
// case-folded map: the entity index is mutated at several sites, and a
// parallel index would silently drift at whichever one a future change
// forgets to update. Runs only on create and rename, never on a read path.
//
// A free function rather than a method — FSStore is at its plimsoll
// max-methods line, and this needs no receiver state beyond the index.
// Callers must hold s.mu.
// idTaken folds on the BARE entity id (meta.ID): any state of an
// entity claims the whole identity, so a new id collides with an
// existing family regardless of which states it has.
//
// except is a BARE id matched case-folded — it skips that entire
// family, not one exact key (a rename may change its own casing, and
// its states must not self-collide either). Wider than the historical
// exact-key skip on purpose.
// familyMember returns any stored state of a bare id, for the invariants
// that need one row of the family and do not care which (TKT-DOFYR1). Map
// iteration order makes the choice arbitrary, which is sound precisely
// because every state of a family shares the property being read.
func familyMember(index map[string]entityMeta, id string) (entityMeta, bool) {
	for _, m := range index {
		if m.ID == id {
			return m, true
		}
	}
	return entityMeta{}, false
}

func idTaken(index map[string]entityMeta, id, except string) bool {
	folded := storeutil.FoldID(id)
	exceptFolded := ""
	if except != "" {
		exceptFolded = storeutil.FoldID(except)
	}
	for _, meta := range index {
		if exceptFolded != "" && storeutil.FoldID(meta.ID) == exceptFolded {
			continue
		}
		if storeutil.FoldID(meta.ID) == folded {
			return true
		}
	}
	return false
}

func (s *FSStore) createEntity(_ context.Context, e *entity.Entity) error {
	if err := storeutil.ValidateID(e.ID); err != nil {
		return err
	}
	if err := storeutil.ValidateProperties(e.Properties); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Under mu, so SetSchemas cannot change the answer before the write.
	if !s.layout.declared(e.Type) {
		return errUnknownType(e.Type)
	}

	key := stateKey(e.ID, e.Face)
	// A soft-deleted id stays held until it is purged, for every face.
	if markedTaken(s, e.ID, "") {
		return store.ErrConflict
	}
	if e.Face.IsImplicit() {
		// Case-folded: on a case-insensitive filesystem (macOS, Windows)
		// "ABC" and "abc" are the same file, so a byte-exact check here
		// would let the write silently overwrite the existing entity
		// (BUG-3RCWNS).
		if idTaken(s.entities, e.ID, "") {
			return store.ErrConflict
		}
	} else {
		// Row-family invariant (TKT-DOFYR1, design doc §6): a state must
		// share the family's type. Enforced at the store so every direct
		// writer hits one choke point. Any sibling answers, since no face
		// heads a family (BUG-HC6I2T removed the rule that a state required
		// the zero-coordinate row).
		if sib, ok := familyMember(s.entities, e.ID); ok && sib.Type != e.Type {
			return storeutil.StateTypeMismatchError(e.ID, e.Face, e.Type, sib.Type)
		}
		if _, exists := s.entities[key]; exists {
			return store.ErrConflict
		}
	}

	// Write to disk
	stored := e.Clone()
	stored.UpdatedAt = time.Now()
	if err := s.writeEntity(stored); err != nil {
		return err
	}

	// Update index
	s.entities[key] = entityMeta{ID: e.ID, Type: e.Type, Face: e.Face}
	s.entityOrder = storeutil.SortedInsertFunc(s.entityOrder, key, storeutil.CompareStateKeys)
	s.notifyPut(stored)

	s.emit(store.Event{
		Op:         store.EventEntityCreated,
		EntityType: e.Type,
		EntityID:   e.ID,
		Face:       e.Face,
	})
	return nil
}

func (s *FSStore) updateEntity(ctx context.Context, e *entity.Entity) error {
	_, err := s.updateEntityIf(ctx, e, store.UpdateCondition{})
	return err
}

// updateEntityIf is the single update core: the version compare and the file
// write happen under ONE acquisition of s.mu, which is what makes this a
// compare-and-swap rather than a check-then-write.
//
// The compare uses the entity freshly loaded from DISK (`old`, which this
// method already needed for the prop-cache diff), not the in-memory index.
// That is deliberate and is the reason fsstore can support CAS at all: a hand
// edit or a `git pull` changes the file without any store write, and a token
// derived from the actual bytes catches that where a per-write counter would
// not.
func (s *FSStore) updateEntityIf(
	_ context.Context, e *entity.Entity, cond store.UpdateCondition,
) (store.EntityVersion, error) {
	if err := storeutil.ValidateProperties(e.Properties); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	// Before any file is written or removed: an update that changes the
	// type to an undeclared one must leave the old file in place.
	if !s.layout.declared(e.Type) {
		return "", errUnknownType(e.Type)
	}

	key := stateKey(e.ID, e.Face)
	meta, exists := s.entities[key]
	if !exists {
		return "", store.ErrNotFound
	}
	// Row-family invariant: a non-default state cannot be re-typed away
	// from its family (TKT-DOFYR1, design doc §6).
	if !e.Face.IsImplicit() && e.Type != meta.Type {
		return "", storeutil.StateTypeMismatchError(e.ID, e.Face, e.Type, meta.Type)
	}

	// Load old entity for prop cache diff — and, when conditional, for the
	// CAS compare.
	old, err := s.loadEntityMeta(meta)
	if err != nil {
		return "", err
	}

	if !cond.IsZero() {
		if actual := store.VersionOf(old); actual != cond.ExpectedVersion {
			return "", &store.VersionConflictError{
				ID: e.ID, Expected: cond.ExpectedVersion, Actual: actual,
			}
		}
	}

	stored := e.Clone()
	stored.UpdatedAt = time.Now()
	if err := s.writeEntity(stored); err != nil {
		return "", err
	}

	// The entity's type determines its file path, so a type change wrote the
	// record at the NEW type's path — the file at the old path must go too,
	// or it would resurrect the stale record on the next reload. Part of the
	// type-change-on-update store contract (storetest UpdateChangesType).
	if meta.Type != e.Type {
		oldKey := s.layout.entityFileKey(meta.Type, e.ID)
		if err := s.rooted.Remove(oldKey); err != nil && !os.IsNotExist(err) {
			return "", err
		}
		s.echoes.Forget(s.layout.absPath(oldKey))
	}

	// Update index
	s.entities[key] = entityMeta{ID: e.ID, Type: e.Type, Face: e.Face}
	s.notifyPut(stored)

	s.emit(store.Event{
		Op:         store.EventEntityUpdated,
		EntityType: e.Type,
		EntityID:   e.ID,
		Face:       e.Face,
	})
	return store.VersionOf(stored), nil
}

// forgetRelations drops index entries for relations whose files have been
// removed from disk. Used on the abort paths of a cascade delete so the
// in-memory view does not keep asserting the existence of files the caller is
// about to record as deleted (TKT-A23L87).
//
// A package function rather than a method on FSStore: the store sits on the
// plimsoll method load line, and this needs only the two index fields.
// Caller must hold s.mu.
func forgetRelations(s *FSStore, metas []relationMeta) {
	for _, rm := range metas {
		key := rm.key()
		delete(s.relations, key)
		s.relationOrder = storeutil.SortedRemove(s.relationOrder, key)
	}
}

// forgetStates drops index entries for state files already removed from disk,
// the entity-side counterpart to forgetRelations. Same reason: on a partial
// cascade delete the caller records these as deleted, so the index must stop
// listing them (TKT-A23L87).
// Caller must hold s.mu.
func (s *FSStore) forgetStates(metas []entityMeta) {
	for _, meta := range metas {
		key := stateKey(meta.ID, meta.Face)
		delete(s.entities, key)
		s.entityOrder = storeutil.SortedRemoveFunc(s.entityOrder, key, storeutil.CompareStateKeys)
		s.notifyFaceDelete(meta.ID, meta.Face)
	}
}

// stateFamily returns every indexed state of the bare id, sorted by
// face (default first), plus every relation touching the id on
// either endpoint. Defensive family scan (works for a headless family
// tolerated from disk, design doc §6); the bare From/To match sweeps
// every tail face. Callers must hold s.mu.
func (s *FSStore) stateFamily(id string) (family []entityMeta, related []relationMeta) {
	for _, meta := range s.entities {
		if meta.ID == id {
			family = append(family, meta)
		}
	}
	slices.SortFunc(family, func(a, b entityMeta) int { return cmp.Compare(a.Face, b.Face) })
	for _, rm := range s.relations {
		if rm.From == id || rm.To == id {
			related = append(related, rm)
		}
	}
	// s.relations is a map, so range order is randomized. Sort by the same
	// (from, type, to, face) identity the key is built from: a partially
	// failed cascade must remove — and therefore report — the same relations
	// in the same order on every run, or DeletedRelations is nondeterministic.
	slices.SortFunc(related, func(a, b relationMeta) int {
		return cmp.Or(
			cmp.Compare(a.From, b.From),
			cmp.Compare(a.Type, b.Type),
			cmp.Compare(a.To, b.To),
			cmp.Compare(a.FromFace, b.FromFace),
		)
	})
	return family, related
}

func (s *FSStore) deleteEntity(_ context.Context, id string, cascade bool) (*store.DeleteResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Delete addresses the whole state FAMILY of the bare id
	// (TKT-DOFYR1): every state row plus all their relations.
	family, related := s.stateFamily(id)
	if len(family) == 0 {
		return nil, store.ErrNotFound
	}

	if !cascade && len(related) > 0 {
		return nil, fmt.Errorf("%w: entity %s has %d relation(s)", store.ErrHasRelations, id, len(related))
	}
	// First, so a failure aborts before anything observable changes.
	if err := dropMarkedEdges(s, id); err != nil {
		return nil, err
	}

	// Load every state for the result and prop cache.
	states := make([]*entity.Entity, 0, len(family))
	for _, meta := range family {
		e, err := s.loadEntityMeta(meta)
		if err != nil {
			return nil, err
		}
		states = append(states, e)
	}

	// Load relations for result. Index-aligned with `related` — one append per
	// entry, no skips — which the removal loop below relies on to pair a
	// removed file with the relation value it represents. Keep it that way.
	deletedRelations := make([]*entity.Relation, 0, len(related))
	for _, rm := range related {
		r, loadErr := s.loadRelationMeta(rm)
		if loadErr != nil {
			r = entity.NewRelation(rm.From, rm.Type, rm.To)
			r.FromFace = rm.FromFace
		}
		deletedRelations = append(deletedRelations, r)
	}

	// Delete relation files first, then the entity files. A real removal
	// error (not "already gone") aborts before the entity files are touched
	// and before the in-memory index is mutated, so the entity is never
	// removed while one of its relations could not be — fail-secure, no
	// orphaned-from entity (BUG-C20T / issue #888). Not transactional: a
	// relation file removed before a later failure stays removed, but the
	// whole op runs under s.mu and the index is updated only on success.
	//
	// Because those removals stick, an abort returns a PARTIAL DeleteResult
	// alongside the error, naming exactly what came off disk (TKT-A23L87 /
	// issue #929). Without it the caller's audit loop reads a nil result and
	// the log denies a deletion that really happened.
	//
	// DeletedEntities stays empty on both abort paths below, and that is
	// exactly true rather than approximately: the relation loop aborts before
	// any entity file is touched, and the entity-file removal aborts on the
	// first failure, before that state is recorded as deleted. There is no
	// path that returns an error with a state file already gone unreported —
	// attachment-dir failure is non-fatal for precisely that reason (below).
	//
	// A file that was ALREADY gone (os.IsNotExist) is not counted — this call
	// did not delete it, and auditing it would over-report.
	removed := make([]*entity.Relation, 0, len(related))
	removedMeta := make([]relationMeta, 0, len(related))
	for i, rm := range related {
		key := s.layout.relationFileKeyMeta(rm)
		if err := s.rooted.Remove(key); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				// Drop the index entries for the files that DID come off disk
				// before handing back the partial result. The caller is about
				// to record those deletions in the audit log, and an index
				// still listing them would have ListRelations returning rows
				// the log says are gone — a live contradiction that outlives
				// the failed call (TKT-A23L87). The entity index is untouched:
				// the entity files are still there.
				forgetRelations(s, removedMeta)
				return &store.DeleteResult{DeletedRelations: removed},
					fmt.Errorf("delete relation file %s: %w", rm.key(), err)
			}
			// Already gone: not deleted BY US, so not reported and not counted.
			// Worth a signal — it means the index and disk had drifted before
			// this call, which nothing else would surface.
			slog.Warn("fsstore: relation file already absent during cascade delete",
				"from", rm.From, "type", rm.Type, "to", rm.To)
		} else {
			removed = append(removed, deletedRelations[i])
			removedMeta = append(removedMeta, rm)
		}
		s.echoes.Forget(s.layout.absPath(key))
	}
	// Same partial-result contract for the state files: a family can be
	// several files, and a failure on the second one leaves the first
	// genuinely deleted. Report the states that came off disk rather than
	// nil, and forget them in the index so it does not keep asserting rows
	// the audit log has recorded as gone (TKT-A23L87).
	removedStates := make([]*entity.Entity, 0, len(family))
	removedFamily := make([]entityMeta, 0, len(family))
	for i, meta := range family {
		key := s.layout.entityFileKey(meta.Type, stateKey(meta.ID, meta.Face))
		if err := s.rooted.Remove(key); err != nil && !errors.Is(err, os.ErrNotExist) {
			forgetRelations(s, removedMeta)
			s.forgetStates(removedFamily)
			return &store.DeleteResult{
				DeletedEntities:  removedStates,
				DeletedRelations: removed,
			}, err
		}
		removedStates = append(removedStates, states[i])
		removedFamily = append(removedFamily, meta)
		s.echoes.Forget(s.layout.absPath(key))
	}

	// Cascade attachments — under the per-entity layout the attachment
	// directory is owned 1:1 by the entity.
	//
	// A failure here is NON-FATAL, deliberately. The entity file and every
	// relation file are already gone by this point, so the delete has
	// materially succeeded; returning an error would tell the caller the
	// operation failed and leave the audit log denying a deletion that
	// happened — the exact failure mode TKT-A23L87 exists to remove, one
	// layer down. An orphaned attachment directory is the lesser evil, and
	// `analyze` already reports orphaned attachment dirs.
	//
	// Note removeAttachmentDir prunes the in-memory attachment index BEFORE
	// any I/O that can fail, so the index is consistent either way.
	if err := s.removeAttachmentDir(id); err != nil {
		slog.Warn("fsstore: entity deleted but its attachment directory could not be removed",
			"entity", id, "error", err)
	}

	// Update index
	for _, meta := range family {
		key := stateKey(meta.ID, meta.Face)
		delete(s.entities, key)
		s.entityOrder = storeutil.SortedRemoveFunc(s.entityOrder, key, storeutil.CompareStateKeys)
		s.notifyFaceDelete(meta.ID, meta.Face)
	}
	// The whole family went, so the bare-id observers hear one delete.
	s.notifyLastFaceDelete(id)

	for _, rm := range related {
		key := rm.key()
		delete(s.relations, key)
		s.relationOrder = storeutil.SortedRemove(s.relationOrder, key)
	}

	result := &store.DeleteResult{
		DeletedEntities:  states,
		DeletedRelations: deletedRelations,
	}
	s.emitFamilyDeleted(family, related)
	return result, nil
}

// deleteFace removes ONE face and only the edges belonging to it
// (TKT-C1XUA8). Contrast deleteEntity above, which sweeps the whole family
// and every incident edge on both sides. The last face is the exception:
// with no entity left, every incident edge goes too (RR-2466U1, see
// store.EntityWriter.DeleteFace).
//
// Keeps that function's fail-secure file ordering: relation files first,
// then the entity file, with a real removal error aborting before the
// in-memory index is touched.
func (s *FSStore) deleteFace(_ context.Context, ref entity.Ref) (*store.DeleteResult, error) {
	if !storeutil.Addressable(ref) {
		return nil, store.ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	id, p := ref.ID, ref.Face

	key := stateKey(id, p)
	meta, ok := s.entities[key]
	if !ok {
		return nil, store.ErrNotFound
	}

	e, err := s.loadEntityMeta(meta)
	if err != nil {
		return nil, err
	}

	// OUTGOING edges on this tail go with the face. INCOMING edges do NOT
	// while a face remains: heads are entity-level (§2.3), so an inbound edge
	// points at the entity and survives its faces. Neither do edges on the
	// zero tail, which the family's identity edges share (see
	// store.EntityWriter.DeleteFace).
	lastFace := s.familySize(id) == 1
	var owned []relationMeta
	for _, rm := range s.relations {
		if (rm.From == id && rm.FromFace == p && !p.IsImplicit()) ||
			(lastFace && (rm.From == id || rm.To == id)) {

			owned = append(owned, rm)
		}
	}
	slices.SortFunc(owned, func(a, b relationMeta) int { return cmp.Compare(a.key(), b.key()) })

	deletedRelations := make([]*entity.Relation, 0, len(owned))
	for _, rm := range owned {
		r, loadErr := s.loadRelationMeta(rm)
		if loadErr != nil {
			r = entity.NewRelation(rm.From, rm.Type, rm.To)
			r.FromFace = rm.FromFace
		}
		deletedRelations = append(deletedRelations, r)
	}

	// A failure part-way reports the relation files that did come off disk
	// and drops them from the index, as deleteEntity does (TKT-A23L87): the
	// caller records those deletions, so the index must not keep listing
	// them. The last face can take many edges, so this is not hypothetical.
	removed := make([]*entity.Relation, 0, len(owned))
	removedMeta := make([]relationMeta, 0, len(owned))
	for i, rm := range owned {
		fileKey := s.layout.relationFileKeyMeta(rm)
		if rerr := s.rooted.Remove(fileKey); rerr != nil && !os.IsNotExist(rerr) {
			forgetRelations(s, removedMeta)
			return &store.DeleteResult{DeletedRelations: removed},
				fmt.Errorf("delete relation file %s: %w", rm.key(), rerr)
		}
		removed = append(removed, deletedRelations[i])
		removedMeta = append(removedMeta, rm)
		s.echoes.Forget(s.layout.absPath(fileKey))
	}
	entKey := s.layout.entityFileKey(meta.Type, key)
	if rerr := s.rooted.Remove(entKey); rerr != nil && !os.IsNotExist(rerr) {
		forgetRelations(s, removedMeta)
		return &store.DeleteResult{DeletedRelations: removed}, rerr
	}
	s.echoes.Forget(s.layout.absPath(entKey))

	// The attachment directory is owned 1:1 by the ENTITY, not by a face, so
	// it only goes when the last face does — a discarded draft must not
	// destroy attachments the surviving faces serve.
	//
	// A failure is non-fatal for the reason deleteEntity gives: the face and
	// its edges are already off disk, so the delete has happened, and
	// removeAttachmentDir prunes the attachment index before any I/O.
	if lastFace {
		if aerr := s.removeAttachmentDir(id); aerr != nil {
			slog.Warn("fsstore: last face deleted but its attachment directory could not be removed",
				"entity", id, "error", aerr)
		}
	}

	delete(s.entities, key)
	s.entityOrder = storeutil.SortedRemoveFunc(s.entityOrder, key, storeutil.CompareStateKeys)
	for _, rm := range owned {
		rk := rm.key()
		delete(s.relations, rk)
		s.relationOrder = storeutil.SortedRemove(s.relationOrder, rk)
	}

	// Face-aware observers are told exactly which face went. Bare-id
	// observers can only express "the entity is gone", so they are
	// notified solely when the last face goes — otherwise they would
	// de-index an entity that still exists.
	s.notifyFaceDelete(id, p)
	if lastFace {
		s.notifyLastFaceDelete(id)
	}

	s.emitFamilyDeleted([]entityMeta{meta}, owned)
	return &store.DeleteResult{
		DeletedEntities:  []*entity.Entity{e},
		DeletedRelations: deletedRelations,
	}, nil
}

// familySize counts the indexed state rows of a bare id. Callers must hold
// s.mu.
func (s *FSStore) familySize(id string) int {
	n := 0
	for _, meta := range s.entities {
		if meta.ID == id {
			n++
		}
	}
	return n
}

// emitFamilyDeleted emits per-state entity-deleted events and per-edge
// relation-deleted events for a cascaded family delete. Each event
// carries its own state's type — the load path tolerates a mistyped
// state on disk, so famType-for-all would misreport it.
func (s *FSStore) emitFamilyDeleted(family []entityMeta, related []relationMeta) {
	for _, meta := range family {
		s.emit(store.Event{
			Op:         store.EventEntityDeleted,
			EntityType: meta.Type,
			EntityID:   meta.ID,
			Face:       meta.Face,
		})
	}
	for _, rm := range related {
		s.emit(store.Event{
			Op:           store.EventRelationDeleted,
			RelationType: rm.Type,
			From:         rm.From,
			To:           rm.To,
			Face:         rm.FromFace,
		})
	}
}

// rewriteRelationFiles rewrites every relation file in metas, moving
// endpoints from oldID to newID; the tail face rides along
// unchanged. Each file is moved by rewriteAs.
func (s *FSStore) rewriteRelationFiles(metas []relationMeta, oldID, newID string) error {
	for _, rm := range metas {
		r, loadErr := s.loadRelationMeta(rm)
		if loadErr != nil {
			r = entity.NewRelation(rm.From, rm.Type, rm.To)
			r.FromFace = rm.FromFace
		}
		if r.From == oldID {
			r.From = newID
		}
		if r.To == oldID {
			r.To = newID
		}
		oldKey := s.layout.relationFileKeyMeta(rm)
		newKey := s.layout.relationFileKeyMeta(relationMeta{From: r.From, Type: r.Type, To: r.To, FromFace: r.FromFace})
		removeOld, err := rewriteAs(s, oldKey, newKey, func() error { return s.writeRelation(r) })
		if err != nil {
			return err
		}
		if removeOld {
			_ = s.rooted.Remove(oldKey)
			s.echoes.Forget(s.layout.absPath(oldKey))
		}
	}
	return nil
}

// rewriteAs writes the file at oldKey as newKey through write, which
// writes newKey. It reports whether the caller must remove oldKey later.
//
// Keys that differ only in case name one file on a case-insensitive disk
// (BUG-XU5O0WO), so removing oldKey after the write would delete the only
// copy. Such a file is renamed to newKey first and then rewritten in place.
// The rename works on both kinds of disk, the file is never missing, and a
// failed write renames it back so the disk still matches the index.
func rewriteAs(s *FSStore, oldKey, newKey string, write func() error) (removeOld bool, err error) {
	if !strings.EqualFold(oldKey, newKey) {
		return true, write()
	}
	if oldKey != newKey {
		if err := s.rooted.Rename(oldKey, newKey); err != nil {
			return false, fmt.Errorf("fsstore: rename %s to %s: %w", oldKey, newKey, err)
		}
		s.echoes.Forget(s.layout.absPath(oldKey))
	}
	if err := write(); err != nil {
		if oldKey != newKey {
			if undoErr := s.rooted.Rename(newKey, oldKey); undoErr != nil {
				err = errors.Join(err, fmt.Errorf("fsstore: undo rename of %s: %w", oldKey, undoErr))
			}
		}
		return false, err
	}
	return false, nil
}

// rekeyEntityIndex moves every state of family onto newID in the entity
// index. The caller holds s.mu.
func rekeyEntityIndex(s *FSStore, family []entityMeta, newID string) {
	for _, meta := range family {
		oldKey := stateKey(meta.ID, meta.Face)
		delete(s.entities, oldKey)
		s.entityOrder = storeutil.SortedRemoveFunc(s.entityOrder, oldKey, storeutil.CompareStateKeys)
		newKey := stateKey(newID, meta.Face)
		s.entities[newKey] = entityMeta{ID: newID, Type: meta.Type, Face: meta.Face}
		s.entityOrder = storeutil.SortedInsertFunc(s.entityOrder, newKey, storeutil.CompareStateKeys)
	}
}

// writeRenamedStates loads every state of family, re-ids it to newID and
// writes it. It returns the written states and the old keys the caller
// must remove once the relations are rewritten (see rewriteAs).
func writeRenamedStates(s *FSStore, family []entityMeta, newID string) ([]*entity.Entity, []string, error) {
	renamedStates := make([]*entity.Entity, 0, len(family))
	staleKeys := make([]string, 0, len(family))
	for _, meta := range family {
		e, err := s.loadEntityMeta(meta)
		if err != nil {
			return nil, nil, err
		}
		renamed := e.Clone()
		renamed.ID = newID
		renamed.UpdatedAt = time.Now()
		oldKey := s.layout.entityFileKey(meta.Type, stateKey(meta.ID, meta.Face))
		newKey := s.layout.entityFileKey(meta.Type, stateKey(newID, meta.Face))
		removeOld, err := rewriteAs(s, oldKey, newKey, func() error { return s.writeEntity(renamed) })
		if err != nil {
			return nil, nil, err
		}
		if removeOld {
			staleKeys = append(staleKeys, oldKey)
		}
		renamedStates = append(renamedStates, renamed)
	}
	return renamedStates, staleKeys, nil
}

func (s *FSStore) renameEntity(_ context.Context, oldID, newID string) (*store.RenameResult, error) {
	if err := storeutil.ValidateID(newID); err != nil {
		return nil, err
	}
	// rewriteMentions reads the index, and building it takes s.mu itself.
	buildMentionIndex(s)

	s.mu.Lock()
	defer s.mu.Unlock()

	// Rename addresses the whole state FAMILY of the bare id
	// (TKT-DOFYR1): every state file is re-keyed onto the new id, and
	// every relation of every state follows.
	family, toUpdate := s.stateFamily(oldID)
	if len(family) == 0 {
		return nil, store.ErrNotFound
	}

	// except=oldID: an entity may change its own casing (abc -> ABC).
	// idTaken folds on the bare id, so ANY state of another entity under
	// the new id is a conflict.
	if idTaken(s.entities, newID, oldID) || markedTaken(s, newID, oldID) {
		return nil, store.ErrConflict
	}
	if err := dropMarkedEdges(s, oldID); err != nil {
		return nil, err
	}

	renamedStates, staleKeys, err := writeRenamedStates(s, family, newID)
	if err != nil {
		return nil, err
	}
	var renamedDefault *entity.Entity
	for _, renamed := range renamedStates {
		if renamed.Face.IsImplicit() {
			renamedDefault = renamed
		}
	}

	if err := s.rewriteRelationFiles(toUpdate, oldID, newID); err != nil {
		return nil, err
	}

	for _, oldKey := range staleKeys {
		_ = s.rooted.Remove(oldKey)
		s.echoes.Forget(s.layout.absPath(oldKey))
	}

	// Move the attachment directory (if any) onto the new ID.
	if err := s.renameAttachmentDir(oldID, newID); err != nil {
		return nil, err
	}

	rekeyEntityIndex(s, family, newID)
	// EVERY face is renamed (TKT-9KZGJO). Indexes key documents per face, so
	// each one needs its own re-key; announcing only the default face would
	// strand every sibling under an id that no longer exists.
	//
	// The default face goes FIRST when it exists. An index implements
	// EntityRenamed as "drop the old family, insert this face", so the first
	// call does the removal and later ones add siblings back — starting with
	// a non-default face would work identically, but leading with the
	// family's identity row keeps the notification order matching every
	// other path.
	//
	// A headless family (tolerated from disk, design doc §6) has no default
	// face and is announced through the faces it does have. Under the Step-1
	// bare-id keying that had to notify NOTHING, since handing an observer a
	// non-default state would overwrite the bare-id document; per-face
	// keying removes that hazard.
	if renamedDefault != nil {
		s.notifyRenamed(oldID, renamedDefault)
	}
	for _, renamed := range renamedStates {
		if renamed.Face.IsImplicit() {
			continue // already announced above
		}
		s.notifyRenamed(oldID, renamed)
	}

	// Update relation index.
	for _, rm := range toUpdate {
		oldKey := rm.key()
		delete(s.relations, oldKey)
		s.relationOrder = storeutil.SortedRemove(s.relationOrder, oldKey)

		newFrom, newTo := rm.From, rm.To
		if newFrom == oldID {
			newFrom = newID
		}
		if newTo == oldID {
			newTo = newID
		}
		newMeta := relationMeta{From: newFrom, Type: rm.Type, To: newTo, FromFace: rm.FromFace}
		newKey := newMeta.key()
		s.relations[newKey] = newMeta
		s.relationOrder = storeutil.SortedInsert(s.relationOrder, newKey)
	}

	for _, renamed := range renamedStates {
		s.emit(store.Event{
			Op:         store.EventEntityUpdated,
			EntityType: renamed.Type,
			EntityID:   newID,
			Face:       renamed.Face,
		})
	}
	rewritten := rewriteMentions(s, oldID, newID)

	return &store.RenameResult{RelationsUpdated: len(toUpdate), MentionsRewritten: rewritten}, nil
}

// writeEntity writes an entity to disk using temp-file + rename.
// Caller must hold s.mu.
func (s *FSStore) writeEntity(e *entity.Entity) error {
	if err := s.codec.writeEntityFile(e); err != nil {
		return err
	}
	noteMentions(s, e)
	return nil
}
