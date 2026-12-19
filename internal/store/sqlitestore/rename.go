package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/storeutil"
)

// IDTakenFolded implements store.FoldedIDReader as one indexed probe of
// the live, the marked and the retired rows. A retired row counts unless its
// successor is the except family, which retireID lets reclaim its own id.
func (s *Store) IDTakenFolded(ctx context.Context, id, except string) (bool, error) {
	var taken bool
	err := s.q().QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM entities WHERE lower(id) = lower(?1) AND lower(id) <> lower(?2))
		OR EXISTS (SELECT 1 FROM marked_entities WHERE lower(id) = lower(?1) AND lower(id) <> lower(?2))
		OR EXISTS (SELECT 1 FROM retired_ids
			WHERE (lower(id) = lower(?1) OR lower(successor) = lower(?1)) AND lower(successor) <> lower(?2))`,
		id, except).Scan(&taken)
	return taken, err
}

// StoredSpellings implements store.FoldedIDReader over the lower(id) indexes.
func (s *Store) StoredSpellings(ctx context.Context, ids []string) (map[string]string, error) {
	var stored []string
	for batch := range slices.Chunk(ids, successorsBatch) {
		args := make([]any, len(batch))
		for i, id := range batch {
			args[i] = storeutil.FoldID(id)
		}
		in := strings.TrimSuffix(strings.Repeat("?,", len(batch)), ",")
		rows, err := s.q().QueryContext(ctx, `
			SELECT id FROM entities WHERE lower(id) IN (`+in+`)
			UNION SELECT id FROM marked_entities WHERE lower(id) IN (`+in+`)`, slices.Concat(args, args)...)
		if err != nil {
			return nil, fmt.Errorf("sqlitestore: stored spellings: %w", err)
		}
		if stored, err = appendIDs(stored, rows); err != nil {
			return nil, fmt.Errorf("sqlitestore: stored spellings: %w", err)
		}
	}
	return storeutil.Spellings(ids, slices.Values(stored)), nil
}

// appendIDs appends the one text column of rows to ids and closes rows.
func appendIDs(ids []string, rows *sql.Rows) ([]string, error) {
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// HighestID returns the highest number among the ids in the series of
// prefix, for sequential id generation.
//
// The caller passes the bare prefix ("FEAT"); the separator is this function's
// business. The range in SQL selects the candidates; which of them count is
// decided in Go by [entity.SequentialNumber], the rule every backend shares
// (BUG-RLBXTG5). SQLite's CAST would yield 0 for a non-numeric suffix, which
// would make "FEAT-abc" indistinguishable from "FEAT-0".
func (s *Store) HighestID(ctx context.Context, prefix string) (int, error) {
	// Every face, DISTINCT by id: states share their family's number
	// (TKT-DOFYR1), so a family must be seen at least once and counting it
	// twice does not change the answer. Scoping to `face = ''` saw a type
	// declaring faces not at all, so the generator minted one id for every
	// entity of it (BUG-HC6I2T).
	sqlText, args := buildHighestIDSQL(prefix)
	rows, err := s.q().QueryContext(ctx, sqlText, args...)
	if err != nil {
		return 0, fmt.Errorf("sqlitestore: highest id for %q: %w", prefix, err)
	}
	defer rows.Close()

	highest := 0
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, fmt.Errorf("sqlitestore: highest id for %q: %w", prefix, err)
		}
		if n, ok := entity.SequentialNumber(id, prefix); ok && n > highest {
			highest = n
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("sqlitestore: highest id for %q: %w", prefix, err)
	}
	return highest, nil
}

// buildHighestIDSQL selects the ids that start with prefix + "-", ASCII case folded,
// as a range on lower(id) that entities_id_lower_key serves (TKT-KQXVF7).
//
// It replaced `id LIKE ? ESCAPE`, which scanned the table: SQLite's LIKE folds
// case, so it cannot use a BINARY index on id, and it is not written as
// lower(id), so it cannot use the lower(id) index either. The range selects
// the same rows. lower() changes ASCII letters only, and LIKE folds ASCII
// only. Both bounds go through lower() in SQL, so the query and the index
// fold with one function, and a prefix holding % or _ needs no escaping.
//
// The exclusive upper bound is prefix + ".", "." being the byte after "-".
//
// marked_entities is read too: a soft-deleted id may yet come back, so it
// must not be minted again. So is retired_ids: both the ids renamed away
// from and their successors are reserved, even after the successor is
// deleted.
func buildHighestIDSQL(prefix string) (sqlText string, args []any) {
	return `SELECT id FROM entities WHERE lower(id) >= lower(?1) AND lower(id) < lower(?2)
		UNION SELECT id FROM marked_entities WHERE lower(id) >= lower(?1) AND lower(id) < lower(?2)
		UNION SELECT id FROM retired_ids WHERE lower(id) >= lower(?1) AND lower(id) < lower(?2)
		UNION SELECT successor FROM retired_ids
		      WHERE lower(successor) >= lower(?1) AND lower(successor) < lower(?2)`,
		[]any{strings.TrimSuffix(prefix, "-") + "-", strings.TrimSuffix(prefix, "-") + "."}
}

// RenameFamily changes an entity's id and re-keys every relation referencing
// it, atomically.
//
// Atomicity is the whole point: a rename that updated the entity and then
// failed mid-way through the relations would leave edges pointing at an id
// that no longer exists. Running inside a transaction — and emitting the
// rename event only after it commits — is what makes the operation safe to
// interrupt.
//
//archplan:sink=write
func (s *Store) RenameFamily(ctx context.Context, oldID, newID string) (*store.RenameResult, error) {
	if err := storeutil.ValidateID(newID); err != nil {
		return nil, fmt.Errorf("sqlitestore: rename to %q: %w", newID, err)
	}

	var result store.RenameResult
	rename := func(tx store.Store) error {
		view, ok := tx.(*Store)
		if !ok { // unreachable: Tx always hands back our own view type
			return errors.New("sqlitestore: unexpected transaction view type")
		}
		return view.renameLocked(ctx, oldID, newID, &result)
	}

	// A nested call joins the caller's transaction rather than opening a
	// second one, so RenameEntity is safe to call from inside a Tx.
	if err := s.Tx(ctx, rename); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Store) renameLocked(
	ctx context.Context, oldID, newID string, result *store.RenameResult,
) error {
	// Rename addresses the whole state FAMILY of the bare id (TKT-DOFYR1); the
	// defensive scan means a headless family (tolerated from disk, never
	// written) still renames rather than reporting ErrNotFound.
	family, err := s.stateFamily(ctx, oldID)
	if err != nil {
		return err
	}
	if len(family) == 0 {
		return fmt.Errorf("sqlitestore: rename %s: %w", oldID, store.ErrNotFound)
	}

	// Check the target explicitly rather than relying on the PRIMARY KEY
	// violation: a UNIQUE error would have to be string-matched to be
	// distinguished from any other constraint failure.
	// Compare folded: IDs are case-insensitive identities, so renaming "other"
	// to "ABC" must conflict when "abc" exists.
	var taken int
	if err := s.q().QueryRowContext(ctx,
		`SELECT count(*) FROM entities WHERE lower(id) = lower(?) AND lower(id) != lower(?)`,
		newID, oldID).Scan(&taken); err != nil {
		return fmt.Errorf("sqlitestore: rename %s: %w", oldID, err)
	}
	if taken == 0 {
		held, err := markedIDTaken(ctx, s, newID, oldID)
		if err != nil {
			return fmt.Errorf("sqlitestore: rename %s: %w", oldID, err)
		}
		if held {
			taken = 1
		}
	}
	if taken > 0 {
		return fmt.Errorf("sqlitestore: rename %s to %s: %w", oldID, newID, store.ErrConflict)
	}
	if err := retireID(ctx, s, oldID, newID); err != nil {
		return err
	}

	renamedAt := sqlitedb.FormatTime(time.Now())
	if _, err := s.write(ctx, `UPDATE entities SET id = ?, updated_at = ?, id_since = ? WHERE id = ?`,
		newID, renamedAt, renamedAt, oldID); err != nil {
		return fmt.Errorf("sqlitestore: rename %s: %w", oldID, err)
	}
	// The search text starts with the id, so each face gets it anew.
	for _, st := range family {
		renamed := st.Clone()
		renamed.ID = newID
		if _, err := s.write(ctx, `UPDATE entities SET search_text = ? WHERE id = ? AND face = ?`,
			search.IndexText(renamed), newID, string(st.Face)); err != nil {
			return fmt.Errorf("sqlitestore: rename %s: %w", oldID, err)
		}
	}

	// Bulk in-place re-key, matching pgstore: one statement per direction
	// rather than delete-and-recreate, so relation identity survives.
	fromRes, ferr := s.write(ctx, `UPDATE relations SET from_id = ? WHERE from_id = ?`, newID, oldID)
	if ferr != nil {
		return fmt.Errorf("sqlitestore: rename %s relations (from): %w", oldID, ferr)
	}
	toRes, terr := s.write(ctx, `UPDATE relations SET to_id = ? WHERE to_id = ?`, newID, oldID)
	if terr != nil {
		return fmt.Errorf("sqlitestore: rename %s relations (to): %w", oldID, terr)
	}
	if _, err := s.write(ctx, dropMarkedEdgesSQL, oldID, oldID); err != nil {
		return fmt.Errorf("sqlitestore: rename %s hidden relations: %w", oldID, err)
	}
	if _, err := s.write(ctx,
		`UPDATE attachments SET entity_id = ? WHERE entity_id = ?`, newID, oldID); err != nil {
		return fmt.Errorf("sqlitestore: rename %s attachments: %w", oldID, err)
	}
	// The address of every renamed row changed; the trigger cleared their
	// elements.
	if _, _, err := fillEntityElements(ctx, s, entityFamilyScope(newID), 0); err != nil {
		return fmt.Errorf("sqlitestore: rename %s elements: %w", oldID, err)
	}
	if _, _, err := fillRelationElements(ctx, s, relationsOfScope(newID), 0); err != nil {
		return fmt.Errorf("sqlitestore: rename %s relation elements: %w", oldID, err)
	}

	fromN, _ := fromRes.RowsAffected()
	toN, _ := toRes.RowsAffected()
	result.RelationsUpdated = int(fromN + toN)

	// EVERY face is announced (TKT-9KZGJO). Indexes key documents per face, so
	// each needs its own re-key; announcing only the default face would strand
	// every sibling under an id that no longer exists. The default face leads
	// when present, matching fs/mem.
	renamedStates := make([]*entity.Entity, 0, len(family))
	for _, st := range family {
		r := st.Clone()
		r.ID = newID
		renamedStates = append(renamedStates, r)
	}
	sort.SliceStable(renamedStates, func(i, j int) bool {
		return renamedStates[i].Face.IsImplicit() && !renamedStates[j].Face.IsImplicit()
	})
	for _, r := range renamedStates {
		s.notifyRenamed(oldID, r)
	}

	// One EventEntityUpdated per face under the NEW id, matching memstore.
	//
	// There is deliberately no rename op in store.EventOp: the Event stream is
	// a coarse staleness signal, and a consumer re-snapshots by id either way.
	// Precise old→new re-keying is the job of store.EntityObserver.EntityRenamed,
	// a separate callback this backend does not yet implement (no derived index
	// is wired to it here — search runs off the full-text index via the generic wrapper).
	// Emitting delete+put instead would make a consumer drop and rebuild state
	// it could have re-keyed.
	for _, r := range renamedStates {
		s.emit(store.Event{
			Op:         store.EventEntityUpdated,
			EntityID:   newID,
			EntityType: r.Type,
			Face:       r.Face,
		})
	}
	return nil
}
