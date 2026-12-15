package pgstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/reconcile"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/storeutil"
)

// checkQueryScope rejects a query this backend cannot answer: the shared
// no-selection rule (storeutil.ValidateEntityQuery).
func checkQueryScope(q store.EntityQuery) error {
	return storeutil.ValidateEntityQuery(q)
}

// --- EntityReader ---

// getEntitySQL reads one face row by its primary key (id, face).
const getEntitySQL = `SELECT id, type, face, properties, content, updated_at
	FROM entities WHERE id = $1 AND face = $2`

// GetEntity returns the face row ref addresses, or store.ErrNotFound. A
// missing face is ErrNotFound even when sibling faces exist.
//
//archplan:sink=read
func (s *Store) GetEntity(ctx context.Context, ref entity.Ref) (*entity.Entity, error) {
	if !storeutil.Addressable(ref) {
		return nil, store.ErrNotFound
	}
	e, err := scanEntity(s.db.QueryRow(ctx, getEntitySQL, ref.ID, string(ref.Face)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return e, nil
}

// ListEntities iterates entities matching q in ascending-ID order, one
// keyset page at a time (see defaultIteratorPageSize). Cursor and Limit
// are ignored (per the EntityReader contract).
func (s *Store) ListEntities(ctx context.Context, q store.EntityQuery) iter.Seq2[*entity.Entity, error] {
	if err := checkQueryScope(q); err != nil {
		return func(yield func(*entity.Entity, error) bool) { yield(nil, err) }
	}
	return pagedSeq(func(after *entity.Ref) ([]*entity.Entity, *entity.Ref, error) {
		sql, args := buildEntityListSQL(q, after, 0)
		return queryPage(ctx, s.db, sql, args, bodyPage(len(q.IDs)), scanEntity, func(e *entity.Entity) entity.Ref {
			return entity.Ref{ID: e.ID, Face: e.Face}
		})
	})
}

// ListEntityHeaders implements store.HeaderReader: the same listing as
// ListEntities with the content column left OUT of the SELECT, so entity
// bodies are never read from disk, never cross the wire, and never land in
// a pgx scan buffer.
//
// This is the point of the capability — the generic fallback in
// store.ListEntityHeaders bounds only retention, whereas here a 20k-row
// scan over ~2 GB of markdown transfers a few MB of ids and properties.
func (s *Store) ListEntityHeaders(
	ctx context.Context, q store.EntityQuery,
) iter.Seq2[store.EntityHeader, error] {
	if err := checkQueryScope(q); err != nil {
		return func(yield func(store.EntityHeader, error) bool) { yield(store.EntityHeader{}, err) }
	}
	plan := idBatchPage(len(q.IDs), len(q.IDs))
	return pagedSeq(func(after *entity.Ref) ([]store.EntityHeader, *entity.Ref, error) {
		sql, args := buildEntityHeaderListSQL(q, after)
		return queryPage(ctx, s.db, sql, args, plan, scanEntityHeader, func(h store.EntityHeader) entity.Ref {
			return entity.Ref{ID: h.ID, Face: h.Face}
		})
	})
}

// parseStateCursor reads an external page cursor's state key ("id" or
// "id@face"). A pre-upgrade cursor parses as a bare id with the zero face,
// so it keeps resuming correctly. An unparseable cursor genuinely RESTARTS
// (nil): comparing against the garbage string would silently skip every row
// sorting below it, which a paging caller cannot tell from end-of-results.
// Internal iterators never come through here; they carry the key typed
// (see pagedSeq).
func parseStateCursor(cursor string) *entity.Ref {
	if cursor == "" {
		return nil
	}
	id, face, err := entity.ParseStateRef(cursor)
	if err != nil {
		return nil
	}
	return &entity.Ref{ID: id, Face: face}
}

// ListEntitiesPage returns a page of entities. A keyset cursor on id keeps
// pages stable; see store.ListEntitiesPage for the contract.
func (s *Store) ListEntitiesPage(ctx context.Context, q store.EntityQuery) (store.Page[*entity.Entity], error) {
	return queryEntityPage(ctx, s.db, q, entityListColumns, scanEntity, func(e *entity.Entity) entity.Ref {
		return entity.Ref{ID: e.ID, Face: e.Face}
	})
}

var _ store.HeaderPager = (*Store)(nil)

// ListEntityHeadersPage implements store.HeaderPager: the page
// ListEntitiesPage reads, with the content column left out of the SELECT.
func (s *Store) ListEntityHeadersPage(
	ctx context.Context, q store.EntityQuery,
) (store.Page[store.EntityHeader], error) {
	return queryEntityPage(ctx, s.db, q, entityHeaderColumns, scanEntityHeader, func(h store.EntityHeader) entity.Ref {
		return entity.Ref{ID: h.ID, Face: h.Face}
	})
}

// queryEntityPage reads q's keyset page of columns, scanning each row with
// scan. key names a row's state, from which the next cursor is made.
func queryEntityPage[T any](
	ctx context.Context, db DBTX, q store.EntityQuery, columns string,
	scan func(scanner) (T, error), key func(T) entity.Ref,
) (store.Page[T], error) {
	if err := checkQueryScope(q); err != nil {
		return store.Page[T]{}, err
	}
	sql, args, err := entityPageSQL(q, columns)
	if err != nil {
		return store.Page[T]{}, err
	}

	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return store.Page[T]{}, err
	}
	defer rows.Close()

	items := make([]T, 0)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return store.Page[T]{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return store.Page[T]{}, err
	}

	var next string
	if q.Limit > 0 && len(items) > q.Limit {
		last := key(items[q.Limit-1])
		items = items[:q.Limit]
		// The cursor is the STATE key so AllFaces pagination resumes
		// mid-family; for default-only queries it degenerates to the
		// historical bare id.
		next = storeutil.EncodeCursor(entity.FormatStateRef(last.ID, last.Face))
	}
	return store.Page[T]{Items: items, NextCursor: next}, nil
}

// CountEntities counts entities matching q.
func (s *Store) CountEntities(ctx context.Context, q store.EntityQuery) (int, error) {
	if err := checkQueryScope(q); err != nil {
		return 0, err
	}
	sql, args := buildEntityCountSQL(q)
	var n int
	if err := s.db.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// buildEntityCountSQL counts the entities in scope.
//
// Under a world it counts PRIMES, not candidate rows: an entity holding
// three faces is ONE entity in the world, so `count(*)` over the widened
// candidate set would over-count exactly those families that have several
// coordinates. `count(DISTINCT id)` is enough here — the world admits at
// most one prime per id, so distinct ids and primes are the same number,
// and it avoids materializing the DISTINCT ON.
//
// Counts must be world-scoped at all (RR-EHER1V): existence in a world is
// the publication bit, so an unscoped tally would tell a published-world
// surface how many unpublished drafts exist.
func buildEntityCountSQL(q store.EntityQuery) (sql string, args []any) {
	q.Faces = q.Faces.FlattenedWhenUnranked(q.Type)
	w := storeutil.RankingWorld(q)
	if w.IsTrivial() {
		where, wargs := entityWhere(q, nil)
		return "SELECT count(*) FROM entities" + where, wargs
	}
	_, candidate := worldSQL(w, "", &args)
	scope := entityScopeWhere(q, candidate, &args)
	return "SELECT count(DISTINCT id) FROM entities" + scope, args
}

// entityPageSQL is the query [Store.ListEntitiesPage] and
// [Store.ListEntityHeadersPage] send for q, selecting columns: the cursor
// decoded and limit+1 rows fetched, the extra row telling whether a further
// page exists.
func entityPageSQL(q store.EntityQuery, columns string) (sql string, args []any, err error) {
	cursorKey, err := storeutil.DecodeCursor(q.Cursor)
	if err != nil {
		return "", nil, err
	}
	fetch := q.Limit
	if fetch > 0 {
		fetch++
	}
	sql, args = buildEntitySelectSQL(q, parseStateCursor(cursorKey), columns, fetch)
	return sql, args, nil
}

// buildHighestIDSQL selects the ids that start with prefix + "-", ASCII case
// folded, as a range on lower(id) that the lower(id) index of each table
// serves: entities_id_lower_key, marked_entities_id_lower_idx,
// retired_ids_id_lower_key and retired_ids_successor_lower_idx.
//
// A range, not `lower(id) LIKE $1`: the planner turns LIKE into an index range
// only when it sees the pattern, and pgx prepares statements, so after five
// executions PostgreSQL plans them generically with the pattern unknown and
// scans the table. The id columns are COLLATE "C", so lower(id) is too: it
// folds ASCII letters only, >= and < compare bytes, and the rows are exactly
// the ids with prefix + "-" as a case-folded byte prefix. Both bounds go
// through lower() in SQL, so the query and the index fold with one function.
// The exclusive upper bound is prefix + ".", "." being the byte after "-".
//
// The fold is the point (BUG-RLBXTG5): ids are case-insensitive identities,
// so a hand-written "Req-7" holds 7 for the prefix "REQ", and a bytewise range
// that missed it let the next mint collide with it.
//
// marked_entities is read too: a soft-deleted id may yet come back, so it
// must not be minted again. So is retired_ids: both the ids renamed away
// from and their successors are reserved, even after the successor is
// deleted.
func buildHighestIDSQL(prefix string) (sql string, args []any) {
	return `SELECT id FROM entities WHERE lower(id) >= lower($1) AND lower(id) < lower($2)
	        UNION SELECT id FROM marked_entities WHERE lower(id) >= lower($1) AND lower(id) < lower($2)
	        UNION SELECT id FROM retired_ids WHERE lower(id) >= lower($1) AND lower(id) < lower($2)
	        UNION SELECT successor FROM retired_ids
	              WHERE lower(successor) >= lower($1) AND lower(successor) < lower($2)`,
		[]any{strings.TrimSuffix(prefix, "-") + "-", strings.TrimSuffix(prefix, "-") + "."}
}

// IDTakenFolded implements store.FoldedIDReader as one indexed probe of
// the live, the marked and the retired rows. A retired row counts unless its
// successor is the except family, which retireID lets reclaim its own id.
func (s *Store) IDTakenFolded(ctx context.Context, id, except string) (bool, error) {
	var taken bool
	err := s.db.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM entities WHERE lower(id) = lower($1) AND lower(id) <> lower($2))
		OR EXISTS (SELECT 1 FROM marked_entities WHERE lower(id) = lower($1) AND lower(id) <> lower($2))
		OR EXISTS (SELECT 1 FROM retired_ids
			WHERE (lower(id) = lower($1) OR lower(successor) = lower($1)) AND lower(successor) <> lower($2))`,
		id, except).Scan(&taken)
	return taken, err
}

// StoredSpellings implements store.FoldedIDReader over the lower(id) indexes.
func (s *Store) StoredSpellings(ctx context.Context, ids []string) (map[string]string, error) {
	folded := make([]string, len(ids))
	for i, id := range ids {
		folded[i] = storeutil.FoldID(id)
	}
	rows, err := s.db.Query(ctx, `
		SELECT id FROM entities WHERE lower(id) = ANY($1::text[])
		UNION SELECT id FROM marked_entities WHERE lower(id) = ANY($1::text[])`, folded)
	if err != nil {
		return nil, fmt.Errorf("pgstore: stored spellings: %w", err)
	}
	stored, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("pgstore: stored spellings: %w", err)
	}
	return storeutil.Spellings(ids, slices.Values(stored)), nil
}

// HighestID returns the highest number among the ids in the series of
// prefix, or 0. The range in SQL selects the candidates; which of them count
// is decided in Go by [entity.SequentialNumber], the rule every backend
// shares.
func (s *Store) HighestID(ctx context.Context, prefix string) (int, error) {
	// Every face, DISTINCT by id: states share their family's number
	// (TKT-DOFYR1), so a family must be seen at least once and counting it
	// twice is harmless. The old `face = ''` predicate saw a faced type not
	// at all, so the generator minted one id for every entity of it
	// (BUG-HC6I2T).
	q, args := buildHighestIDSQL(prefix)
	rows, err := s.db.Query(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	highest := 0
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		if n, ok := entity.SequentialNumber(id, prefix); ok && n > highest {
			highest = n
		}
	}
	return highest, rows.Err()
}

// --- EntityWriter ---

// originValues returns the origin_* and proposal SQL values for the
// boundary-populated store.Origin and store.Proposal on ctx. A zero Origin maps to NULLs, never to empty
// strings or a placeholder kind: NULL is the "direct edit" encoding a reader
// distinguishes a hand edit by, exactly as NULL last_edited_by_* is the
// "unknown editor" encoding (0006 / RR-U964M0).
//
// Every create/update calls this, so an unmarked write CLEARS a previously
// stamped origin. That is intended — the columns describe the most recent
// write, so a hand edit of a copied row stops the row claiming to be a copy.
func originValues(ctx context.Context) originCols {
	c := originColumns(store.OriginFrom(ctx))
	c.proposal = store.ProposalFrom(ctx).Column()
	return c
}

// CreateEntity inserts a new entity. Returns store.ErrConflict if the ID
// exists. The created entity (with server-assigned updated_at) is delivered
// to observers and an EventEntityCreated is emitted after commit.
//
//archplan:sink=write
func (s *Store) CreateEntity(ctx context.Context, e *entity.Entity) error {
	if err := validateID(e.ID); err != nil {
		return err
	}

	props, err := marshalProps(e.Properties)
	if err != nil {
		return err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	// Serialize this write against a concurrent DeleteEntity of the same id
	// (see lockFamily). Taken for EVERY create, not just a faced one: the
	// racing delete sweeps the whole family, so a bare create must contend
	// with it too.
	if lockErr := lockFamily(ctx, tx, e.ID); lockErr != nil {
		return lockErr
	}
	// A soft-deleted id stays held until it is purged, and a retired id or
	// its successor for good. Checked under the family lock, which MarkDeleted and
	// RenameFamily also take.
	if held, heldErr := markedIDTaken(ctx, tx, e.ID, ""); heldErr != nil {
		return heldErr
	} else if held {
		return store.ErrConflict
	}
	if held, heldErr := retiredIDTaken(ctx, tx, e.ID); heldErr != nil {
		return heldErr
	} else if held {
		return store.ErrConflict
	}

	{
		// Row-family invariant (TKT-DOFYR1, design doc §6): a state shares
		// the family's type. ANY sibling answers — no face heads a family
		// (BUG-HC6I2T), so the first state of a new family finds none and is
		// legal; only a DIVERGENT type is refused.
		//
		// FOR SHARE still matters, for a narrower reason than before. It no
		// longer prevents a headless state (there is no such thing now), but
		// it pins the sibling this check read: without it, under READ
		// COMMITTED, a concurrent delete of that row could commit between
		// probe and insert and a second writer could then create the same
		// family under a different type, leaving two types in one family —
		// the invariant this probe exists to hold.
		// No LIMIT: the lock must cover the WHOLE family, because
		// DeleteEntity locks the whole family FOR UPDATE and the two only
		// serialize when they contend on the same rows. Locking one
		// arbitrary row would let a delete of a DIFFERENT row of the same
		// family commit in the window, and the state inserted here would
		// survive its family (verified by
		// TestDeleteEntity_RacingStateCreateLeavesNoHeadlessFace).
		//
		// Every row of a family shares a type, so reading the first of them
		// answers the type question regardless of how many are locked.
		//
		// Runs for EVERY face including the zero coordinate. Gating it on
		// `!e.Face.IsImplicit()` was complete only while every family
		// necessarily had a zero-coordinate row; a family created
		// named-face-first would then take a zero-coordinate write with no
		// type check at all.
		var famType string
		probeErr := tx.QueryRow(ctx,
			`SELECT type FROM entities WHERE id = $1 FOR SHARE`, e.ID).Scan(&famType)
		switch {
		case errors.Is(probeErr, pgx.ErrNoRows):
			// First state of a new family: nothing to disagree with.
		case probeErr != nil:
			return probeErr
		case famType != e.Type:
			return storeutil.StateTypeMismatchError(e.ID, e.Face, e.Type, famType)
		}
	}

	editorUser, editorTool := store.AttributionColumns(ctx)
	o := originValues(ctx)
	const q = `
		INSERT INTO entities (id, face, type, properties, content, search_text, updated_at,
		                      last_edited_by_user, last_edited_by_tool,
		                      origin_kind, origin_source, origin_source_face,
		                      origin_source_type, origin_definition,
		                      mention_targets, mentions_hash,
		                      proposal,
		                      element_hash, element_fp0, element_fp1, element_fp2, element_fp3)
		VALUES ($1, $2, $3, $4, $5, $6, now(), $7, $8, $9, $10, $11, $12, $13, $14, $15,
		        $16, $17, $18, $19, $20, $21)
		ON CONFLICT (id, face) DO NOTHING
		RETURNING updated_at`
	readProps, err := unmarshalProps(props)
	if err != nil {
		return fmt.Errorf("pgstore: element of %s: %w", e.ID, err)
	}
	el := reconcile.EntityRowColumns(e.Ref(), e.Type, readProps, e.Content)
	targets, hash := mentionColumns(e.Content)
	var updatedAt time.Time
	err = tx.QueryRow(ctx, q, append([]any{e.ID, e.Face, e.Type, props, e.Content, entitySearchText(e),
		editorUser, editorTool,
		o.kind, o.source, o.sourceFace, o.sourceType, o.definition, targets, hash, o.proposal},
		reconcile.ColumnArgs(el)...)...).Scan(&updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrConflict
	}
	// ON CONFLICT (id) only swallows a clash on the byte-exact primary key. A
	// clash on the case-folded identity index (entities_id_lower_key, e.g.
	// creating "ABC" when "abc" exists) surfaces as a unique violation instead
	// — it is the same "already exists" outcome, so it maps to ErrConflict
	// rather than leaking a driver error (BUG-3RCWNS). A clash on a derived
	// unique index (rela_derived_uniq__*, TKT-3Q0GP1) instead maps to
	// store.UniquePropertyError naming the property; mapConflict discriminates by
	// constraint name and passes non-23505 errors through unchanged.
	if err != nil {
		return s.mapConflict(err)
	}

	ev := store.Event{Op: store.EventEntityCreated, EntityType: e.Type, EntityID: e.ID, Face: e.Face}
	s.notify(ctx, tx, ev) // cross-process NOTIFY, atomic with the write
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	stored := e.Clone()
	stored.UpdatedAt = updatedAt
	s.notifyPut(stored)
	s.emit(ev)
	return nil
}

// UpdateEntity overwrites an existing entity. Returns store.ErrNotFound if the
// entity does not exist.
//
//archplan:sink=write
func (s *Store) UpdateEntity(ctx context.Context, e *entity.Entity) error {
	_, err := s.updateEntityIf(ctx, e, store.UpdateCondition{})
	return err
}

// updateEntityIf is the single update core. The unconditional path is this
// same function with a zero condition, so there is ONE update statement rather
// than two that could drift — which is exactly what happened while this branch
// sat unrebased: develop added the `face` predicate and the origin columns to
// its UpdateEntity, and a separate CAS statement silently kept the old shape.
//
// When cond is non-zero the row is read FOR UPDATE and compared in Go before
// the write, inside the same transaction. See [Store.UpdateEntityIf] for why
// the compare cannot be a SQL predicate.
func (s *Store) updateEntityIf(
	ctx context.Context, e *entity.Entity, cond store.UpdateCondition,
) (store.EntityVersion, error) {
	props, err := marshalProps(e.Properties)
	if err != nil {
		return "", err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	if !cond.IsZero() {
		// FOR UPDATE: hold the row until commit so a concurrent writer on
		// another connection (and another PROCESS) serializes behind us
		// instead of racing. Addressed by (id, face), like every other read
		// here: since content-states an id names a FAMILY, and comparing
		// against the default face would let a write to one face pass a
		// condition computed from another.
		current, scanErr := scanEntity(tx.QueryRow(ctx,
			`SELECT id, type, face, properties, content, updated_at
			 FROM entities WHERE id = $1 AND face = $2 FOR UPDATE`, e.ID, e.Face))
		if errors.Is(scanErr, pgx.ErrNoRows) {
			return "", store.ErrNotFound
		}
		if scanErr != nil {
			return "", scanErr
		}
		if actual := store.VersionOf(current); actual != cond.ExpectedVersion {
			// Return before committing; the deferred rollback releases the
			// lock and guarantees nothing was written.
			return "", &store.VersionConflictError{
				ID: e.ID, Expected: cond.ExpectedVersion, Actual: actual,
			}
		}
	}

	if !e.Face.IsImplicit() {
		// Row-family invariant: a non-default state cannot be re-typed
		// away from its family (TKT-DOFYR1, design doc §6).
		var curType string
		probeErr := tx.QueryRow(ctx,
			`SELECT type FROM entities WHERE id = $1 AND face = $2`, e.ID, e.Face).Scan(&curType)
		if errors.Is(probeErr, pgx.ErrNoRows) {
			return "", store.ErrNotFound
		}
		if probeErr != nil {
			return "", probeErr
		}
		if curType != e.Type {
			return "", storeutil.StateTypeMismatchError(e.ID, e.Face, e.Type, curType)
		}
	}

	editorUser, editorTool := store.AttributionColumns(ctx)
	// Stamped unconditionally, including the NULL case: an unmarked write must
	// CLEAR a prior origin, or a hand edit of a copied row would inherit the
	// copy's provenance and its swept version would claim to be a copy.
	o := originValues(ctx)
	const q = `
		UPDATE entities
		SET type = $3, properties = $4, content = $5, search_text = $6,
		    updated_at = now(), seq = nextval('rela_seq'),
		    last_edited_by_user = $7, last_edited_by_tool = $8,
		    origin_kind = $9, origin_source = $10, origin_source_face = $11,
		    origin_source_type = $12, origin_definition = $13,
		    mention_targets = $14, mentions_hash = $15,
		    proposal = $16,
		    element_hash = $17, element_fp0 = $18, element_fp1 = $19, element_fp2 = $20, element_fp3 = $21
		WHERE id = $1 AND face = $2
		RETURNING updated_at, element_hash IS NULL`
	readProps, err := unmarshalProps(props)
	if err != nil {
		return "", fmt.Errorf("pgstore: element of %s: %w", e.ID, err)
	}
	el := reconcile.EntityRowColumns(e.Ref(), e.Type, readProps, e.Content)
	targets, hash := mentionColumns(e.Content)
	var (
		updatedAt time.Time
		cleared   bool
	)
	err = tx.QueryRow(ctx, q, append([]any{e.ID, e.Face, e.Type, props, e.Content, entitySearchText(e),
		editorUser, editorTool,
		o.kind, o.source, o.sourceFace, o.sourceType, o.definition, targets, hash, o.proposal},
		reconcile.ColumnArgs(el)...)...).
		Scan(&updatedAt, &cleared)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", store.ErrNotFound
	}
	if err != nil {
		// An update can violate a derived unique index too — e.g. an automation
		// sets a unique property to a value another entity already holds
		// (TKT-3Q0GP1). mapConflict names the property for a rela_derived_uniq__*
		// clash and passes other errors through unchanged.
		return "", s.mapConflict(err)
	}
	if cleared {
		// The content changed but its canonical hash did not, so the
		// trigger could not tell this write from one that ignored the
		// element (migration 0042). Store it again.
		if _, _, err := fillEntityElements(ctx, tx, entityRowScope(e.Ref()), 0); err != nil {
			return "", err
		}
	}

	ev := store.Event{Op: store.EventEntityUpdated, EntityType: e.Type, EntityID: e.ID, Face: e.Face}
	s.notify(ctx, tx, ev)
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}

	stored := e.Clone()
	stored.UpdatedAt = updatedAt
	s.notifyPut(stored)
	s.emit(ev)
	// Computed from `stored`, not from `e`: the stored copy is the one the
	// next reader will see.
	return store.VersionOf(stored), nil
}

// UpdateEntityIf implements the compare-and-swap write (TKT-34XS2R).
//
// # Why a row lock rather than a WHERE predicate
//
// The obvious shape — fold the expected version into the UPDATE's WHERE and
// treat zero rows affected as the conflict — does not work here: the version
// is a hash over DECODED properties (see [store.VersionOf]), and `properties`
// is JSONB whose stored byte encoding is not canonical. Two encodings of the
// same map would hash differently, so the predicate would reject writes that
// ought to succeed. Recomputing the hash in SQL would mean reimplementing
// Go's map ordering and value formatting in PL/pgSQL and keeping the two
// byte-identical forever — a correctness trap, not an optimization.
//
// So the compare is done in Go, over a row read with `FOR UPDATE` inside the
// same transaction as the write. That is what makes this atomic ACROSS
// PROCESSES, which is the whole point of the ticket: the row lock is held
// until commit, so a second process running this same path blocks at its own
// SELECT until the first commits, then reads the NEW version and correctly
// reports a conflict. It cannot observe the pre-write value and overwrite.
//
// Contrast the pre-CAS behavior, which is what `writeMu` could never fix: two
// rela-server processes against one database (docs/postgres-backend.md) each
// read, each compute, and the later write silently discards the earlier one.
//
//archplan:sink=write
func (s *Store) UpdateEntityIf(
	ctx context.Context, e *entity.Entity, cond store.UpdateCondition,
) (store.EntityVersion, error) {
	return s.updateEntityIf(ctx, e, cond)
}

// DeleteFamily removes every face of id. Without cascade, returns
// store.ErrHasRelations if any relation references it. With cascade, deletes
// referencing relations and the entity's attachments in one transaction,
// returning the removed rows.
//
//archplan:sink=write
func (s *Store) DeleteFamily(ctx context.Context, id string, cascade bool) (*store.DeleteResult, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	// Lock the family id before deciding what it holds, so a concurrent
	// CreateEntity of the same id cannot land a row between the scan below
	// and the sweep. Without it the scan runs on a READ COMMITTED snapshot
	// that misses a face committed in that window, and that face survives a
	// delete which has already destroyed the entity's inbound relations and
	// attachments — an intact-looking row whose graph was amputated.
	//
	// A ROW lock cannot do this job (it was `face = ''`, then `WHERE id`):
	// the racing create is adding a face that does not exist yet, and once
	// this delete commits there are no rows of the family left to contend on.
	// The lock has to be on the id itself. See lockFamily.
	if lockErr := lockFamily(ctx, tx, id); lockErr != nil {
		return nil, lockErr
	}
	// Delete addresses the whole state FAMILY of the bare id
	// (TKT-DOFYR1): the WHERE id = $1 statements below sweep every
	// state row, and the bare From/To match sweeps every relation tail.
	family, err := scanEntities(ctx, tx,
		`SELECT id, type, face, properties, content, updated_at
		 FROM entities WHERE id = $1 ORDER BY face ASC`, id)
	if err != nil {
		return nil, err
	}
	if len(family) == 0 {
		return nil, store.ErrNotFound
	}

	related, err := scanRelations(ctx, tx,
		`SELECT from_id, from_face, rel_type, to_id, properties, content, updated_at
		 FROM relations WHERE from_id = $1 OR to_id = $1
		 ORDER BY from_id, from_face, rel_type, to_id`, id)
	if err != nil {
		return nil, err
	}
	if !cascade && len(related) > 0 {
		return nil, fmt.Errorf("%w: entity %s has %d relation(s)", store.ErrHasRelations, id, len(related))
	}

	if _, err := tx.Exec(ctx, `DELETE FROM relations WHERE from_id = $1 OR to_id = $1`, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, dropMarkedEdgesSQL, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM attachments WHERE entity_id = $1`, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM entities WHERE id = $1`, id); err != nil {
		return nil, err
	}

	// Build the events and NOTIFY for each inside the tx (atomic with the
	// deletes), then commit, then fan out to in-process subscribers.
	evs := make([]store.Event, 0, len(family)+len(related))
	for _, fe := range family {
		evs = append(evs, store.Event{
			Op: store.EventEntityDeleted, EntityType: fe.Type, EntityID: id, Face: fe.Face,
		})
	}
	for _, r := range related {
		evs = append(evs, store.Event{
			Op: store.EventRelationDeleted, RelationType: r.Type, From: r.From, To: r.To,
			Face: r.FromFace,
		})
	}
	// Record a tombstone for each deletion in the same tx, so the change-feed
	// catch-up ("what changed since seq X") can report removals that the live
	// rows no longer reflect.
	if err := s.writeTombstonesForEvents(ctx, tx, evs); err != nil {
		return nil, err
	}
	for _, ev := range evs {
		s.notify(ctx, tx, ev)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// One face-aware call per face, then the bare-id observers hear that
	// the entity is gone — the same sequence fs/mem emit.
	for _, fe := range family {
		notifyFaceDelete(s, id, fe.Face)
	}
	notifyLastFaceDelete(s, id)
	s.emitAll(evs)

	return &store.DeleteResult{DeletedEntities: family, DeletedRelations: related}, nil
}

// DeleteFace removes ONE face row and only the edges belonging to it
// (TKT-C1XUA8).
//
// Contrast DeleteFamily above, whose three statements are all `WHERE id =
// $1` / `from_id = $1 OR to_id = $1` and sweep the entire family plus every
// incident edge on both sides. Reusing that shape here would make
// discarding a draft destroy the published face and cut every inbound link
// unrelated entities hold on it — so this deletes by (id, face) and only
// outgoing edges on the matching tail. The last face is the exception: with
// no entity left, every incident edge goes too (RR-2466U1, see
// store.EntityWriter.DeleteFace).
//
//archplan:sink=write
func (s *Store) DeleteFace(ctx context.Context, ref entity.Ref) (*store.DeleteResult, error) {
	if !storeutil.Addressable(ref) {
		return nil, store.ErrNotFound
	}
	id, p := ref.ID, ref.Face
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	// Same family lock as DeleteFamily and CreateEntity, for the sibling
	// count below. A faced type stores no bare row, so the row lock this
	// replaces locked nothing (BUG-J3PBFN): a create of a new face could
	// commit after the count saw zero siblings, and the attachment and
	// last-face edge sweeps below then deleted what the new face serves.
	if lockErr := lockFamily(ctx, tx, id); lockErr != nil {
		return nil, lockErr
	}
	face, err := scanEntities(ctx, tx,
		`SELECT id, type, face, properties, content, updated_at
		 FROM entities WHERE id = $1 AND face = $2`, id, string(p))
	if err != nil {
		return nil, err
	}
	if len(face) == 0 {
		return nil, store.ErrNotFound
	}

	var size int
	if cerr := tx.QueryRow(ctx,
		`SELECT count(*) FROM entities WHERE id = $1`, id).Scan(&size); cerr != nil {
		return nil, cerr
	}
	last := size == 1

	// OUTGOING edges on this tail only while a face remains. INCOMING edges
	// are then deliberately NOT matched: heads are entity-level (§2.3), so
	// an inbound edge points at the entity and survives its faces. The last
	// face takes every incident edge, as DeleteFamily does. A non-last
	// implicit face takes none: its zero tail is shared with the family's
	// identity edges (see store.EntityWriter.DeleteFace).
	ownedWhere, ownedArgs := `from_id = $1 AND from_face = $2 AND from_face <> ''`, []any{id, string(p)}
	if last {
		ownedWhere, ownedArgs = `from_id = $1 OR to_id = $1`, []any{id}
	}
	owned, err := scanRelations(ctx, tx,
		`SELECT from_id, from_face, rel_type, to_id, properties, content, updated_at
		 FROM relations WHERE `+ownedWhere+`
		 ORDER BY from_id, from_face, rel_type, to_id`, ownedArgs...)
	if err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `DELETE FROM relations WHERE `+ownedWhere, ownedArgs...); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM entities WHERE id = $1 AND face = $2`, id, string(p)); err != nil {
		return nil, err
	}

	// Attachments are keyed to the bare id, so they belong to the ENTITY, not
	// to a face: only sweep them once the last face is gone. A discarded
	// draft must not destroy attachments the surviving faces serve.
	if last {
		if _, err := tx.Exec(ctx,
			`DELETE FROM attachments WHERE entity_id = $1`, id); err != nil {
			return nil, err
		}
	}

	evs := make([]store.Event, 0, len(owned)+1)
	evs = append(evs, store.Event{
		Op: store.EventEntityDeleted, EntityType: face[0].Type, EntityID: id, Face: p,
	})
	for _, r := range owned {
		evs = append(evs, store.Event{
			Op: store.EventRelationDeleted, RelationType: r.Type, From: r.From, To: r.To,
			Face: r.FromFace,
		})
	}
	if err := s.writeTombstonesForEvents(ctx, tx, evs); err != nil {
		return nil, err
	}
	for _, ev := range evs {
		s.notify(ctx, tx, ev)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// The face-aware observers learn which face went; the bare-id ones hear
	// nothing until the family is empty, since a bare-id delete cannot
	// address a face and acting on it would de-index a live entity.
	notifyFaceDelete(s, id, p)
	if last {
		notifyLastFaceDelete(s, id)
	}
	s.emitAll(evs)

	return &store.DeleteResult{DeletedEntities: face, DeletedRelations: owned}, nil
}

// scanEntities drains a multi-row entity query.
func scanEntities(ctx context.Context, db DBTX, sql string, args ...any) ([]*entity.Entity, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*entity.Entity
	for rows.Next() {
		e, err := scanEntity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// rekeyStateFamily re-keys every state row of oldID onto newID in place
// (TKT-DOFYR1): WHERE id = $1 sweeps the family, RETURNING hands back
// each renamed state, and search_text is recomputed PER STATE from that
// state's own content — one writer for the column (see
// entitySearchText); splicing the new ID over the old prefix in SQL
// risks a mixed-case prefix and assumes lower() preserves byte length,
// which is not true for all Unicode the store permits. renamed is the
// default face for observers, nil for a headless family.
func rekeyStateFamily(
	ctx context.Context, tx pgx.Tx, oldID, newID string,
) (states []*entity.Entity, renamed *entity.Entity, err error) {
	states, err = scanEntities(ctx, tx,
		`UPDATE entities SET id = $2, updated_at = now(), id_since = now(), seq = nextval('rela_seq')
		 WHERE id = $1
		 RETURNING id, type, face, properties, content, updated_at`, oldID, newID)
	if err != nil {
		return nil, nil, err
	}
	for _, st := range states {
		if _, err = tx.Exec(ctx,
			`UPDATE entities SET search_text = $3 WHERE id = $1 AND face = $2`,
			newID, st.Face, entitySearchText(st)); err != nil {
			return nil, nil, err
		}
		if st.Face.IsImplicit() {
			renamed = st
		}
	}
	return states, renamed, nil
}

// renameTargetFree returns store.ErrConflict when newID is taken by another
// entity or held by a soft-deleted one.
func renameTargetFree(ctx context.Context, tx pgx.Tx, newID, oldID string) error {
	// lower(...) so a rename onto an existing entity's case-variant conflicts
	// (BUG-3RCWNS); `id <> $2` lets an entity change its OWN casing
	// (abc -> ABC), which is a legitimate rename and not a self-collision.
	// Matches the entities_id_lower_key index, so this uses it.
	var exists bool
	err := tx.QueryRow(ctx,
		`SELECT true FROM entities WHERE lower(id) = lower($1) AND id <> $2`,
		newID, oldID).Scan(&exists)
	if err == nil {
		return store.ErrConflict
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	held, err := markedIDTaken(ctx, tx, newID, oldID)
	if err != nil {
		return err
	}
	if held {
		return store.ErrConflict
	}
	return nil
}

// prepareRename locks both ids, checks that oldID exists and newID is free,
// and retires oldID, inside the rename's transaction.
func prepareRename(ctx context.Context, tx pgx.Tx, oldID, newID string) error {
	if err := lockRenamePair(ctx, tx, oldID, newID); err != nil {
		return err
	}
	var exists bool
	err := tx.QueryRow(ctx, `SELECT true FROM entities WHERE id = $1`, oldID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := renameTargetFree(ctx, tx, newID, oldID); err != nil {
		return err
	}
	return retireID(ctx, tx, oldID, newID)
}

// RenameFamily changes an entity's ID, rewriting every relation endpoint and
// re-keying attachments atomically. Returns store.ErrNotFound if oldID is
// absent, store.ErrConflict if newID exists.
//
//archplan:sink=write
func (s *Store) RenameFamily(ctx context.Context, oldID, newID string) (*store.RenameResult, error) {
	if err := validateID(newID); err != nil {
		return nil, err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	if prepErr := prepareRename(ctx, tx, oldID, newID); prepErr != nil {
		return nil, prepErr
	}

	renamedStates, renamed, err := rekeyStateFamily(ctx, tx, oldID, newID)
	if err != nil {
		return nil, err
	}
	if len(renamedStates) == 0 {
		// The family vanished between the existence probe and the
		// UPDATE (concurrent delete under READ COMMITTED): not-found,
		// never an index panic.
		return nil, store.ErrNotFound
	}
	newType := renamedStates[0].Type

	// Capture the relation triples that reference oldID BEFORE re-keying them.
	// A rename changes a relation's primary key (from_id/to_id), so to an
	// id-keyed change-feed reader the OLD triple is removed and the NEW one is
	// created. We tombstone the old triples below so the catch-up reports the
	// removal — otherwise a peer keeps a ghost edge forever.
	oldTriples, err := scanRelations(ctx, tx,
		`SELECT from_id, from_face, rel_type, to_id, properties, content, updated_at
		 FROM relations WHERE from_id = $1 OR to_id = $1
		 ORDER BY from_id, from_face, rel_type, to_id`, oldID)
	if err != nil {
		return nil, err
	}

	tag, err := tx.Exec(ctx,
		`UPDATE relations SET from_id = $2, seq = nextval('rela_seq') WHERE from_id = $1`, oldID, newID)
	if err != nil {
		return nil, err
	}
	updated := tag.RowsAffected()
	tag, err = tx.Exec(ctx,
		`UPDATE relations SET to_id = $2, seq = nextval('rela_seq') WHERE to_id = $1`, oldID, newID)
	if err != nil {
		return nil, err
	}
	updated += tag.RowsAffected()
	if _, err := tx.Exec(ctx, dropMarkedEdgesSQL, oldID); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx,
		`UPDATE attachments SET entity_id = $2, seq = nextval('rela_seq') WHERE entity_id = $1`,
		oldID, newID); err != nil {
		return nil, err
	}
	// The id is part of every re-keyed row's hash and address; the trigger
	// cleared their elements.
	if _, _, err := fillEntityElements(ctx, tx, entityFamilyScope(newID), 0); err != nil {
		return nil, err
	}
	if _, _, err := fillRelationElements(ctx, tx, relationsOfScope(newID), 0); err != nil {
		return nil, err
	}

	// Tombstone the removed identities (the old entity id and each old relation
	// triple) in the same tx, so the durable manifest reports a rename as the
	// removal of oldID that it is, from an id-keyed client's view. The re-keyed
	// rows already carry the new ids with fresh seqs (the "create" half).
	for _, st := range renamedStates {
		if err := s.writeEntityTombstone(ctx, tx, oldID, st.Face, newType); err != nil {
			return nil, err
		}
	}
	for _, r := range oldTriples {
		if err := s.writeRelationTombstone(ctx, tx, r.From, r.FromFace, r.Type, r.To); err != nil {
			return nil, err
		}
	}

	// A rename presents to other processes as "the new entity changed" (they
	// re-snapshot). NOTIFY inside the tx; commit; then fan out in-process —
	// one event per state, like every write (TKT-DOFYR1).
	evs := make([]store.Event, 0, len(renamedStates))
	for _, st := range renamedStates {
		evs = append(evs, store.Event{
			Op: store.EventEntityUpdated, EntityType: newType, EntityID: newID, Face: st.Face,
		})
	}
	for _, ev := range evs {
		s.notify(ctx, tx, ev)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// EVERY face is renamed, default face first when it exists (an index
	// implements EntityRenamed as "drop the old family, insert this face",
	// so the first call removes and later ones add siblings back) — the
	// sequence fs/mem emit. The values are the in-tx RETURNING rows, so a
	// concurrent delete after commit cannot leave the index stale.
	if renamed != nil {
		notifyRenamed(s, oldID, renamed)
	}
	for _, st := range renamedStates {
		if st.Face.IsImplicit() {
			continue
		}
		notifyRenamed(s, oldID, st)
	}
	s.emitAll(evs)

	return &store.RenameResult{RelationsUpdated: int(updated)}, nil
}

// --- observers ---

// Observers hear about EVERY face (TKT-9KZGJO), the contract [store.FaceObserver]
// states for every backend and storetest.RunObserverTests pins: indexes key
// documents per face, and one that never hears about a draft cannot search
// a world that selects drafts. Inside a Tx every notification is deferred to
// the outer commit (tx.go).
func (s *Store) notifyPut(e *entity.Entity) {
	if s.txPending != nil {
		s.txPending.add(func(p *Store) { p.notifyPut(e) })
		return
	}
	for _, o := range s.observers {
		_ = o.EntityPut(e)
	}
}

// notifyFaceDelete announces the removal of ONE face to the face-aware
// observers only; the two observer kinds are mutually exclusive per delete.
//
// Package functions rather than methods: *Store sits at its plimsoll method
// load line, and that line is a ratchet to narrow, not a budget to spend.
func notifyFaceDelete(s *Store, id string, p entity.Face) {
	if s.txPending != nil {
		s.txPending.add(func(st *Store) { notifyFaceDelete(st, id, p) })
		return
	}
	for _, o := range s.observers {
		if fo, ok := o.(store.FaceObserver); ok {
			_ = fo.EntityFaceDelete(id, p)
		}
	}
}

// notifyLastFaceDelete tells the bare-id observers the entity is gone.
// Face-aware observers already had one call per face.
func notifyLastFaceDelete(s *Store, id string) {
	if s.txPending != nil {
		s.txPending.add(func(st *Store) { notifyLastFaceDelete(st, id) })
		return
	}
	for _, o := range s.observers {
		if _, ok := o.(store.FaceObserver); ok {
			continue
		}
		_ = o.EntityDelete(id)
	}
}

// notifyRenamed fans out a rename to all observers, one call per face; the
// rename path emits this INSTEAD OF the EntityDelete(oldID)+EntityPut pair.
func notifyRenamed(s *Store, oldID string, renamed *entity.Entity) {
	if s.txPending != nil {
		s.txPending.add(func(st *Store) { notifyRenamed(st, oldID, renamed) })
		return
	}
	for _, o := range s.observers {
		_ = o.EntityRenamed(oldID, renamed)
	}
}

// --- row scanning + helpers ---

// scanner abstracts pgx.Row and pgx.Rows for shared scan helpers.
type scanner interface {
	Scan(dest ...any) error
}

func scanEntity(row scanner) (*entity.Entity, error) {
	var (
		id, typ, content, ptr string
		props                 []byte
		updatedAt             time.Time
	)
	if err := row.Scan(&id, &typ, &ptr, &props, &content, &updatedAt); err != nil {
		return nil, err
	}
	e := entity.New(id, typ)
	e.Face = entity.Face(ptr)
	e.Content = content
	e.UpdatedAt = updatedAt
	var err error
	if e.Properties, err = unmarshalProps(props); err != nil {
		return nil, err
	}
	return e, nil
}

func scanEntityHeader(row scanner) (store.EntityHeader, error) {
	var (
		id, typ, ptr string
		props        []byte
		updatedAt    time.Time
	)
	if err := row.Scan(&id, &typ, &ptr, &props, &updatedAt); err != nil {
		return store.EntityHeader{}, err
	}
	h := store.EntityHeader{ID: id, Type: typ, Face: entity.Face(ptr), UpdatedAt: updatedAt}
	var err error
	if h.Properties, err = unmarshalProps(props); err != nil {
		return store.EntityHeader{}, err
	}
	return h, nil
}

// buildEntityListSQL builds the SELECT + WHERE + ORDER BY for entity
// listings. after, when non-nil, resumes after that state key. Ordering is
// ascending (id, face): for the default-only zero-value query that is
// exactly the contract's historical ascending-id order (the face column is
// constant ”); under AllFaces the states of an id sort immediately after
// its default row. limit, when positive, bounds the page in SQL.
//
// That contiguity is a SHARED contract, not a pgstore detail: fs/mem
// match it via storeutil.CompareStateKeys, which orders their index by
// the same (bare id, face) tuple. It is load-bearing for world
// resolution, which buffers one family and decides at end-of-family
// (TKT-WAV8XP). Note fs/mem need an explicit comparator to get here —
// they key on the JOINED "id@face" string, and '@' (0x40) sorts after
// the digits (0x30-0x39), so plain string order puts PAGE-10's family
// inside PAGE-1's. Changing either side's ordering breaks the other.
func buildEntityListSQL(q store.EntityQuery, after *entity.Ref, limit int) (sql string, args []any) {
	return buildEntitySelectSQL(q, after, entityListColumns, limit)
}

// entityListColumns are the columns scanEntity reads, in its order.
const entityListColumns = "id, type, face, properties, content, updated_at"

// entityHeaderColumns are entityListColumns WITHOUT content, in the order
// scanEntityHeader reads them.
const entityHeaderColumns = "id, type, face, properties, updated_at"

// buildEntityHeaderListSQL mirrors buildEntityListSQL WITHOUT the content
// column.
func buildEntityHeaderListSQL(q store.EntityQuery, after *entity.Ref) (sql string, args []any) {
	return buildEntitySelectSQL(q, after, entityHeaderColumns, 0)
}

// buildEntitySelectSQL is the shared body of the two list builders: the
// same scope and ordering over a different column list. limit, when
// positive, is the number of rows to return; zero returns every row.
//
// For the DEFAULT world it is the historical flat SELECT, allocating and
// costing exactly what it did before worlds existed — a project that
// never declares a face must pay nothing (store.WorldScope.IsTrivial).
//
// For a real world it becomes DISTINCT ON (id) over the candidate rows,
// ordered by (id, rank), which picks each family's prime in one pass.
// Resolution cannot be a row predicate — see worldSQL — so the shape has
// to change, not just the WHERE clause.
//
// The keyset pages over PRIMES, not over candidate rows, so under a world
// it is a strict comparison on id alone, applied to the candidates: it
// removes whole families and never lets a page start mid-family, which
// would resolve a prime from a partial view (the wrong-prime hazard
// storeutil.PaginateWorldPrimes exists to avoid). Comparing (id, face)
// against the resolved prime instead would yield an entity twice when a
// face it now prefers was written between two pages.
//
// A page also bounds the DISTINCT ON itself (TKT-KQXVF7). Without that the
// planner costs the subquery as if every prime were read, so it sorts the
// whole type rather than walking entities_type_id_face_idx in id order and
// stopping. The bound is exact: primes come out one per id in id order, and
// the keyset already removed the families before the cursor.
func buildEntitySelectSQL(q store.EntityQuery, after *entity.Ref, columns string, limit int) (sql string, args []any) {
	q.Faces = q.Faces.FlattenedWhenUnranked(q.Type)
	w := storeutil.RankingWorld(q)
	if w.IsTrivial() {
		where, wargs := entityWhere(q, after)
		return `SELECT ` + columns + ` FROM entities` + where + ` ORDER BY id ASC, face ASC` + limitClause(limit), wargs
	}

	// ONE worldSQL call produces both expressions, so the coordinate
	// parameters are bound exactly once and the rank's placeholders are
	// the same ones the candidate predicate uses.
	rank, candidate := worldSQL(w, "", &args)
	scope := entityScopeWhere(q, candidate, &args)
	if after != nil {
		args = append(args, after.ID)
		scope += fmt.Sprintf(" AND id > $%d", len(args))
	}
	inner := `SELECT DISTINCT ON (id) ` + columns + ` FROM entities` + scope +
		` ORDER BY id ASC, (` + rank + `) ASC, face ASC` + limitClause(limit)
	return `SELECT ` + columns + ` FROM (` + inner + `) p ORDER BY id ASC, face ASC` + limitClause(limit), args
}

// limitClause is " LIMIT n" for a positive n and empty otherwise.
// Interpolated rather than bound: n is an int the store computed, and a
// literal lets the planner cost the page as the fraction it is.
func limitClause(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf(" LIMIT %d", n)
}

// entityScopeWhere builds the WHERE clause for a WORLD-scoped listing:
// the world's candidate predicate (already built, so its coordinate
// parameters are bound once and shared with the rank expression) plus
// the query's own type/IDs filters.
//
// It carries no keyset condition: the caller appends one that removes
// whole families only (see buildEntitySelectSQL).
func entityScopeWhere(q store.EntityQuery, candidate string, args *[]any) string {
	conds := []string{candidate}
	if q.Type != "" {
		*args = append(*args, q.Type)
		conds = append(conds, fmt.Sprintf("type = $%d", len(*args)))
	}
	if len(q.IDs) > 0 {
		*args = append(*args, q.IDs)
		conds = append(conds, fmt.Sprintf("id = ANY($%d)", len(*args)))
	}
	conds = appendFaceInCond(conds, q.FaceIn, args)
	return " WHERE " + strings.Join(conds, " AND ")
}

// faceSelectionCond renders a selection that ranks nothing as a row
// predicate on alias's face column (alias "" for an unqualified column): the
// default world is `face = ”`, AtFaces is `face = ANY($n)` (an empty set is
// `false`), AllFaces has no condition ("") and the zero selection is `false`.
// A non-default InWorld selection is never passed here; it needs worldSQL's
// rank as well.
func faceSelectionCond(sel store.FaceSelection, alias string, args *[]any) string {
	col := "face"
	if alias != "" {
		col = alias + ".face"
	}
	if faces, ok := sel.Faces(); ok {
		switch len(faces) {
		case 0:
			return "false"
		case 1:
			// Equality, not = ANY: the hot single-face reads keep the plan
			// the per-face index was built for. The implicit face is a
			// literal so a partial index guarded on it still matches.
			if faces[0] == entity.ImplicitFace {
				return col + " = ''"
			}
			*args = append(*args, faces[0].String())
			return fmt.Sprintf("%s = $%d", col, len(*args))
		}
		vals := make([]string, len(faces))
		for i, f := range faces {
			vals[i] = f.String()
		}
		*args = append(*args, vals)
		return fmt.Sprintf("%s = ANY($%d)", col, len(*args))
	}
	if sel.IsAll() {
		return ""
	}
	if sel.IsZero() {
		return "false" // fail closed: a caller that skipped Validate reads nothing
	}
	return col + " = ''"
}

// appendFaceInCond ANDs the FaceIn set beside whatever scope predicate the
// caller already built (TKT-O7R2A1).
//
// It sits BESIDE the world's candidate predicate rather than replacing it, and
// before the rank: the world proposes candidates, this narrows them, and the
// caller's DISTINCT ON still picks exactly one row per id. An entity whose
// top-choice face is excluded therefore falls through to the next candidate
// the reader may see instead of vanishing.
//
// Empty set: no condition. Nil FaceIn means every face, which is what every
// pre-faces caller and every wildcard read grant passes, so the emitted SQL is
// byte-identical to before.
func appendFaceInCond(conds []string, faces []entity.Face, args *[]any) []string {
	if len(faces) == 0 {
		return conds
	}
	vals := make([]string, len(faces))
	for i, f := range faces {
		vals[i] = f.String()
	}
	*args = append(*args, vals)
	return append(conds, fmt.Sprintf("face = ANY($%d)", len(*args)))
}

func entityWhere(q store.EntityQuery, after *entity.Ref) (where string, args []any) {
	var conds []string
	// A selection that ranks nothing: the default world (`face = ''`, the
	// historical query for faceless projects), AllFaces or AtFaces.
	//
	// A non-default world does NOT come through here: it needs the
	// widened candidate predicate plus a rank, which only
	// buildEntitySelectSQL can pair up — see entityScopeWhere.
	if c := faceSelectionCond(q.Faces, "", &args); c != "" {
		conds = append(conds, c)
	}
	conds = appendFaceInCond(conds, q.FaceIn, &args)
	if q.Type != "" {
		args = append(args, q.Type)
		conds = append(conds, fmt.Sprintf("type = $%d", len(args)))
	}
	if len(q.IDs) > 0 {
		args = append(args, q.IDs)
		conds = append(conds, fmt.Sprintf("id = ANY($%d)", len(args)))
	}
	if after != nil {
		// Row-wise comparison matches the (id, face) ordering.
		args = append(args, after.ID)
		idArg := len(args)
		args = append(args, string(after.Face))
		conds = append(conds, fmt.Sprintf("(id, face) > ($%d, $%d)", idArg, len(args)))
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// marshalProps encodes a property map for storage. It is the ONE place
// properties become JSON in this backend — entity rows, relation rows and
// both version tables — so the text gate lives here rather than at each
// caller: encoding/json substitutes U+FFFD for invalid UTF-8 without an
// error, and the first fix for BUG-X7ICNM gated only the four CRUD entry
// points and left the version writers open.
func marshalProps(p map[string]any) ([]byte, error) {
	if err := storeutil.ValidateProperties(p); err != nil {
		return nil, err
	}
	if len(p) == 0 {
		return []byte("{}"), nil
	}
	return json.Marshal(p)
}

// unmarshalProps decodes a JSONB properties blob into a Go map, normalizing
// numbers so whole values are int (see normalizeJSONNumbers). An empty blob
// yields an empty (non-nil) map.
func unmarshalProps(raw []byte) (map[string]any, error) {
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if m == nil {
		return map[string]any{}, nil
	}
	return normalizeJSONMap(m), nil
}

// normalizeJSONNumbers walks a decoded JSON value (decoded with UseNumber) and
// converts json.Number to int when it has no fractional part, else float64.
// Without this, every numeric property round-trips as float64 — but callers
// (and the conformance suite) store and expect plain int for whole numbers,
// matching the in-memory backends. Strings, bools, and nested
// maps/slices are preserved structurally.
func normalizeJSONNumbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return int(i)
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
		return t.String()
	case map[string]any:
		return normalizeJSONMap(t)
	case []any:
		for i := range t {
			t[i] = normalizeJSONNumbers(t[i])
		}
		return t
	default:
		return v
	}
}

func normalizeJSONMap(m map[string]any) map[string]any {
	for k, v := range m {
		m[k] = normalizeJSONNumbers(v)
	}
	return m
}

// entitySearchText is the search_text column of e. [search.IndexText] is the
// one writer for it; migration 0014 composes existing rows the same way.
func entitySearchText(e *entity.Entity) string { return search.IndexText(e) }

// familyAdvisoryLockKey namespaces the per-entity family lock. Distinct from
// migrateAdvisoryLockKey, reconcileAdvisoryLockKey and sweepAdvisoryLockKey —
// the four must never alias. "RELF" (RELA Family).
const familyAdvisoryLockKey int64 = 0x52_45_4c_46

// lockFamily serializes CreateEntity and DeleteEntity on ONE entity id.
//
// # Why a row lock is not enough
//
// DeleteEntity locks the family FOR UPDATE, but a create adding a face that
// does not exist yet has no row to contend on — and once the delete commits
// there are no rows left at all. So the create proceeds and its face survives
// a delete of the entity, with the inbound relations and attachments the
// delete already swept (`WHERE from_id = $1 OR to_id = $1`) gone. The survivor
// looks intact while its graph has been amputated, which is worse than either
// a clean delete or a clean refusal.
//
// Before BUG-HC6I2T the headless-state rule made this unreachable: the create
// found no zero-coordinate row and was refused. Removing that rule (no face is
// privileged) removed the refusal, so the serialization has to be explicit.
//
// # Scope and contention
//
// Keyed on the ID, so writes to DIFFERENT entities never contend — the lock
// costs nothing on the common path. Two ids whose hash collides serialize with
// each other, which is a latency cost on a rare pair and never a correctness
// one.
//
// The id is hashed TOGETHER WITH the schema because advisory locks are
// database-global and both key slots are spent here (namespace + value), so a
// bare hashtext(id) would make two tenants sharing a database serialize their
// writes to same-named entities. Same reasoning as migrateAdvisoryLockKey.
func lockFamily(ctx context.Context, tx DBTX, id string) error {
	_, err := tx.Exec(ctx,
		`SELECT pg_advisory_xact_lock($1::int, hashtext($2 || '\x1f' || current_schema()))`,
		familyAdvisoryLockKey, id)
	return err
}
