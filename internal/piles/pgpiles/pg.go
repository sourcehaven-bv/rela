// Package pgpiles is the PostgreSQL-backed [piles.Store].
//
// It exists because the KV backend rewrites one document per change, so
// several rela-server processes against one database would lose each other's
// writes. Here a pile is a row and an item is a row (migration 0021), in the
// tenant's schema like every other table.
//
// # Relationship to the store
//
// This package does not depend on internal/store; a pile is not graph
// content. It shares the store's connection pool, injected by the composition
// root, as pgcomments does.
//
// # Concurrency
//
// Create and add run in one transaction that first takes a per-owner advisory
// lock, so the pile cap and the eviction see a serialized view of the owner's
// piles. The lock is scoped by schema as well as owner, because advisory locks
// are database-global and two tenants must not serialize behind each other.
package pgpiles

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/piles"
)

// DBTX is the database handle this store runs on: a *pgxpool.Pool in
// production. Restated here rather than imported from pgstore, because this
// package must not depend on the store layer.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Store is the PostgreSQL piles backend.
type Store struct {
	db DBTX
}

var _ piles.Store = (*Store)(nil)

// New constructs a Store over db.
//
// Nil: rejected, so a wiring mistake fails at construction rather than at the
// first pile someone creates.
func New(db DBTX) (*Store, error) {
	if db == nil {
		return nil, errors.New("pgpiles: New requires a database handle")
	}
	return &Store{db: db}, nil
}

// nameIndex is the unique index that refuses a duplicate name.
const nameIndex = "piles_owner_name_idx"

// keyIndex is the unique index that refuses a second copy of a declared pile.
const keyIndex = "piles_owner_key_idx"

// idKey is the primary key that refuses a duplicate pile id.
const idKey = "piles_pkey"

const pileColumns = `id, owner, key, name, icon, created_at, updated_at`

// itemColumns are the item columns scanItem reads, after the pile id.
const itemColumns = `entity_id, face, added_at, actor, reason, read_at`

// lockOwner serializes the owner's creates and adds for the rest of tx.
func lockOwner(ctx context.Context, tx pgx.Tx, owner string) error {
	_, err := tx.Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtext('piles:' || current_schema()), hashtext($1))`, owner)
	if err != nil {
		return fmt.Errorf("pgpiles: lock owner: %w", err)
	}
	return nil
}

// isNameClash reports whether err is the duplicate-name refusal.
func isNameClash(err error) bool { return isUniqueViolation(err, nameIndex) }

// isUniqueViolation reports whether err is a unique violation of constraint.
func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}

// ListPiles returns the owner's piles with their items, oldest pile first.
func (s *Store) ListPiles(ctx context.Context, owner string) ([]piles.Pile, error) {
	rows, err := s.db.Query(ctx, `
		SELECT `+pileColumns+` FROM piles WHERE owner = $1 ORDER BY created_at, id`, owner)
	if err != nil {
		return nil, fmt.Errorf("pgpiles: list piles: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanPile)
	if err != nil {
		return nil, fmt.Errorf("pgpiles: list piles: %w", err)
	}
	if len(out) == 0 {
		return []piles.Pile{}, nil
	}

	// One query for every pile's items, in stack order.
	itemRows, err := s.db.Query(ctx, `
		SELECT i.pile_id, i.entity_id, i.face, i.added_at, i.actor, i.reason, i.read_at
		FROM pile_items i JOIN piles p ON p.id = i.pile_id
		WHERE p.owner = $1
		ORDER BY i.pile_id, i.seq DESC`, owner)
	if err != nil {
		return nil, fmt.Errorf("pgpiles: list items: %w", err)
	}
	defer itemRows.Close()
	byPile := make(map[string][]piles.Item, len(out))
	for itemRows.Next() {
		var pileID string
		it, err := scanItem(itemRows, &pileID)
		if err != nil {
			return nil, fmt.Errorf("pgpiles: list items: %w", err)
		}
		byPile[pileID] = append(byPile[pileID], it)
	}
	if err := itemRows.Err(); err != nil {
		return nil, fmt.Errorf("pgpiles: list items: %w", err)
	}
	for i := range out {
		if items, ok := byPile[out[i].ID]; ok {
			out[i].Items = items
		}
	}
	return out, nil
}

// GetPile returns one of the owner's piles with its items.
func (s *Store) GetPile(ctx context.Context, owner, id string) (piles.Pile, error) {
	return s.onePile(ctx, `SELECT `+pileColumns+` FROM piles WHERE owner = $1 AND id = $2`, owner, id)
}

// PileByName finds the owner's pile by case-insensitive name, among the
// piles without a key.
func (s *Store) PileByName(ctx context.Context, owner, name string) (piles.Pile, error) {
	return s.onePile(ctx,
		`SELECT `+pileColumns+` FROM piles WHERE owner = $1 AND key = '' AND lower(name) = lower($2)`, owner, name)
}

// PileByKey finds the owner's declared pile with that key.
func (s *Store) PileByKey(ctx context.Context, owner, key string) (piles.Pile, error) {
	if key == "" {
		return piles.Pile{}, piles.ErrNotFound
	}
	return s.onePile(ctx, `SELECT `+pileColumns+` FROM piles WHERE owner = $1 AND key = $2`, owner, key)
}

func (s *Store) onePile(ctx context.Context, query string, args ...any) (piles.Pile, error) {
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return piles.Pile{}, fmt.Errorf("pgpiles: get pile: %w", err)
	}
	p, err := pgx.CollectExactlyOneRow(rows, scanPile)
	if errors.Is(err, pgx.ErrNoRows) {
		return piles.Pile{}, piles.ErrNotFound
	}
	if err != nil {
		return piles.Pile{}, fmt.Errorf("pgpiles: get pile: %w", err)
	}
	items, err := s.items(ctx, p.ID)
	if err != nil {
		return piles.Pile{}, err
	}
	p.Items = items
	return p, nil
}

// items returns one pile's items in pile order.
func (s *Store) items(ctx context.Context, pileID string) ([]piles.Item, error) {
	rows, err := s.db.Query(ctx, `
		SELECT pile_id, `+itemColumns+` FROM pile_items
		WHERE pile_id = $1 ORDER BY seq DESC`, pileID)
	if err != nil {
		return nil, fmt.Errorf("pgpiles: read items: %w", err)
	}
	defer rows.Close()
	out := []piles.Item{}
	for rows.Next() {
		var ignored string
		it, err := scanItem(rows, &ignored)
		if err != nil {
			return nil, fmt.Errorf("pgpiles: read items: %w", err)
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pgpiles: read items: %w", err)
	}
	return out, nil
}

func scanPile(row pgx.CollectableRow) (piles.Pile, error) {
	var p piles.Pile
	err := row.Scan(&p.ID, &p.Owner, &p.Key, &p.Name, &p.Icon, &p.Created, &p.Updated)
	p.Created, p.Updated = p.Created.UTC(), p.Updated.UTC()
	p.Items = []piles.Item{}
	return p, err
}

func scanItem(row pgx.Row, pileID *string) (piles.Item, error) {
	var id, face, actor, reason string
	var added time.Time
	var readAt *time.Time
	if err := row.Scan(pileID, &id, &face, &added, &actor, &reason, &readAt); err != nil {
		return piles.Item{}, err
	}
	it := piles.Item{
		Ref: entity.Ref{ID: id, Face: entity.Face(face)}, Added: added.UTC(), Actor: actor, Reason: reason,
	}
	if readAt != nil {
		it.ReadAt = readAt.UTC()
	}
	return it, nil
}

// CreatePile stores p with refs as its first items, under the owner lock.
func (s *Store) CreatePile(ctx context.Context, p piles.Pile, refs []entity.Ref, maxPiles, maxItems int) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, p.Owner); err != nil {
			return err
		}
		if p.Key == "" {
			// Declared piles count toward no limit: the schema bounds them.
			var count int
			if err := tx.QueryRow(ctx,
				`SELECT count(*) FROM piles WHERE owner = $1 AND key = ''`, p.Owner).Scan(&count); err != nil {
				return fmt.Errorf("pgpiles: count piles: %w", err)
			}
			if count >= maxPiles {
				return piles.ErrLimit
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO piles (`+pileColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			p.ID, p.Owner, p.Key, p.Name, p.Icon, p.Created, p.Updated)
		if isNameClash(err) {
			return piles.ErrNameTaken
		}
		if isUniqueViolation(err, keyIndex) {
			return piles.ErrKeyTaken
		}
		if isUniqueViolation(err, idKey) {
			return piles.ErrIDTaken
		}
		if err != nil {
			return fmt.Errorf("pgpiles: create pile: %w", err)
		}
		_, err = insertItems(ctx, tx, p.ID, piles.FirstUnique(refs, maxItems), piles.AddOptions{Now: p.Created})
		return err
	})
}

// UpdatePile renames or re-icons a pile.
func (s *Store) UpdatePile(ctx context.Context, owner, id, name, icon string, now time.Time) error {
	tag, err := s.db.Exec(ctx, `
		UPDATE piles SET name = $3, icon = $4, updated_at = $5 WHERE owner = $1 AND id = $2`,
		owner, id, name, icon, now)
	if isNameClash(err) {
		return piles.ErrNameTaken
	}
	if err != nil {
		return fmt.Errorf("pgpiles: update pile: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return piles.ErrNotFound
	}
	return nil
}

// DeletePile removes a pile; its items go with it through ON DELETE CASCADE.
func (s *Store) DeletePile(ctx context.Context, owner, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM piles WHERE owner = $1 AND id = $2`, owner, id)
	if err != nil {
		return fmt.Errorf("pgpiles: delete pile: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return piles.ErrNotFound
	}
	return nil
}

// AddItems puts refs on top of the pile in one transaction under the owner
// lock. Past the cap it evicts per opts.Overflow or, with
// [piles.KeepExisting], inserts only the fresh refs that fit.
func (s *Store) AddItems(
	ctx context.Context, owner, id string, refs []entity.Ref, opts piles.AddOptions,
) (int, error) {
	added := 0
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, owner); err != nil {
			return err
		}
		if err := ownedBy(ctx, tx, owner, id); err != nil {
			return err
		}
		todo := piles.FirstUnique(refs, opts.MaxItems)
		if opts.Overflow == piles.KeepExisting {
			var err error
			if todo, err = fitting(ctx, tx, id, todo, opts); err != nil {
				return err
			}
		}
		n, err := insertItems(ctx, tx, id, todo, opts)
		if err != nil {
			return err
		}
		added = n
		if n == 0 {
			return nil
		}
		order := `seq DESC`
		if opts.Overflow == piles.EvictReadFirst {
			order = `(read_at IS NULL) DESC, seq DESC`
		}
		_, err = tx.Exec(ctx, `
			DELETE FROM pile_items WHERE pile_id = $1 AND seq NOT IN (
				SELECT seq FROM pile_items WHERE pile_id = $1 ORDER BY `+order+` LIMIT $2)`, id, opts.MaxItems)
		if err != nil {
			return fmt.Errorf("pgpiles: evict: %w", err)
		}
		return nil
	})
	return added, err
}

// fitting returns the refs to write: those not yet on the pile, cut to the
// room left under the cap when opts.Overflow is [piles.KeepExisting], plus,
// with opts.Bump, those already on it. Every add to a pile holds the owner
// lock, so the items cannot change before the insert.
func fitting(
	ctx context.Context, tx pgx.Tx, pileID string, refs []entity.Ref, opts piles.AddOptions,
) ([]entity.Ref, error) {
	rows, err := tx.Query(ctx, `SELECT entity_id, face FROM pile_items WHERE pile_id = $1`, pileID)
	if err != nil {
		return nil, fmt.Errorf("pgpiles: read items: %w", err)
	}
	present, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (entity.Ref, error) {
		var id, face string
		scanErr := row.Scan(&id, &face)
		return entity.Ref{ID: id, Face: entity.Face(face)}, scanErr
	})
	if err != nil {
		return nil, fmt.Errorf("pgpiles: read items: %w", err)
	}
	room := len(refs)
	if opts.Overflow == piles.KeepExisting {
		room = max(opts.MaxItems-len(present), 0)
	}
	out := make([]entity.Ref, 0, len(refs))
	for _, r := range refs {
		switch {
		case slices.Contains(present, r):
			if opts.Bump {
				out = append(out, r)
			}
		case room > 0:
			out = append(out, r)
			room--
		}
	}
	return out, nil
}

// insertItems writes refs as the newest items, the first ref newest, and
// returns how many were added or, with opts.Bump, moved to the top. Rows go
// in last ref first, one statement each in a single batch, so the sequence
// hands the first ref the highest seq; a single INSERT ... SELECT would
// leave that order to the planner.
func insertItems(ctx context.Context, tx pgx.Tx, pileID string, refs []entity.Ref, opts piles.AddOptions) (int, error) {
	if len(refs) == 0 {
		return 0, nil
	}
	conflict := `DO NOTHING`
	if opts.Bump {
		conflict = `DO UPDATE SET seq = nextval('pile_item_seq'), added_at = EXCLUDED.added_at,
			actor = EXCLUDED.actor, reason = EXCLUDED.reason, read_at = NULL`
	}
	batch := &pgx.Batch{}
	for _, r := range slices.Backward(refs) {
		batch.Queue(`
			INSERT INTO pile_items (pile_id, entity_id, face, added_at, actor, reason) VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (pile_id, entity_id, face) `+conflict,
			pileID, r.ID, string(r.Face), opts.Now, opts.Actor, opts.Reason)
	}
	results := tx.SendBatch(ctx, batch)
	inserted := 0
	for range refs {
		tag, err := results.Exec()
		if err != nil {
			_ = results.Close()
			return 0, fmt.Errorf("pgpiles: add items: %w", err)
		}
		inserted += int(tag.RowsAffected())
	}
	if err := results.Close(); err != nil {
		return 0, fmt.Errorf("pgpiles: add items: %w", err)
	}
	return inserted, nil
}

// RemoveItems drops refs from the pile, ignoring refs not on it.
func (s *Store) RemoveItems(ctx context.Context, owner, id string, refs []entity.Ref) error {
	if err := ownedBy(ctx, s.db, owner, id); err != nil {
		return err
	}
	if len(refs) == 0 {
		return nil
	}
	ids, faces := split(refs)
	_, err := s.db.Exec(ctx, `
		DELETE FROM pile_items i
		USING unnest($2::text[], $3::text[]) AS r(entity_id, face)
		WHERE i.pile_id = $1 AND i.entity_id = r.entity_id AND i.face = r.face`, id, ids, faces)
	if err != nil {
		return fmt.Errorf("pgpiles: remove items: %w", err)
	}
	return nil
}

// MarkRead stamps unread items naming refs, or all unread items, with now.
func (s *Store) MarkRead(ctx context.Context, owner, id string, refs []entity.Ref, all bool, now time.Time) error {
	if err := ownedBy(ctx, s.db, owner, id); err != nil {
		return err
	}
	if all {
		_, err := s.db.Exec(ctx,
			`UPDATE pile_items SET read_at = $2 WHERE pile_id = $1 AND read_at IS NULL`, id, now)
		if err != nil {
			return fmt.Errorf("pgpiles: mark read: %w", err)
		}
		return nil
	}
	if len(refs) == 0 {
		return nil
	}
	ids, faces := split(refs)
	_, err := s.db.Exec(ctx, `
		UPDATE pile_items i SET read_at = $4
		FROM unnest($2::text[], $3::text[]) AS r(entity_id, face)
		WHERE i.pile_id = $1 AND i.entity_id = r.entity_id AND i.face = r.face AND i.read_at IS NULL`,
		id, ids, faces, now)
	if err != nil {
		return fmt.Errorf("pgpiles: mark read: %w", err)
	}
	return nil
}

// PruneItems drops items read before readBefore or added before addedBefore.
func (s *Store) PruneItems(ctx context.Context, owner, id string, readBefore, addedBefore time.Time) error {
	if err := ownedBy(ctx, s.db, owner, id); err != nil {
		return err
	}
	if readBefore.IsZero() && addedBefore.IsZero() {
		return nil
	}
	var rb, ab *time.Time
	if !readBefore.IsZero() {
		rb = &readBefore
	}
	if !addedBefore.IsZero() {
		ab = &addedBefore
	}
	_, err := s.db.Exec(ctx, `
		DELETE FROM pile_items WHERE pile_id = $1 AND (
			($2::timestamptz IS NOT NULL AND read_at < $2) OR ($3::timestamptz IS NOT NULL AND added_at < $3))`,
		id, rb, ab)
	if err != nil {
		return fmt.Errorf("pgpiles: prune items: %w", err)
	}
	return nil
}

// RenameEntity rewrites items naming oldID, in one transaction. Where the
// new ref is already on a pile, the existing item keeps its place and the
// renamed one is dropped.
//
// It copies each item to the new id, keeping its seq and so its place, and
// then deletes the old rows. ON CONFLICT DO NOTHING makes the copy skip a
// (pile, new id, face) that exists, including one a concurrent add commits
// mid-statement; an UPDATE of the key would fail with a unique violation
// there.
func (s *Store) RenameEntity(ctx context.Context, oldID, newID string) error {
	if oldID == newID {
		return nil
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO pile_items (pile_id, entity_id, face, seq, added_at, actor, reason, read_at)
			SELECT pile_id, $2, face, seq, added_at, actor, reason, read_at FROM pile_items WHERE entity_id = $1
			ON CONFLICT DO NOTHING`, oldID, newID); err != nil {
			return fmt.Errorf("pgpiles: rename items: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM pile_items WHERE entity_id = $1`, oldID); err != nil {
			return fmt.Errorf("pgpiles: rename drop old items: %w", err)
		}
		return nil
	})
}

// RenameOwner moves oldOwner's piles to newOwner, in one transaction under
// both owner locks.
//
// It runs for a renamed person, whose new id is fresh, so newOwner normally
// holds no piles. If it does, they can only be a leftover the delete hook
// missed: where one clashes by name with a moved pile, the moved pile wins and
// the leftover is dropped, so the unique name index still holds.
func (s *Store) RenameOwner(ctx context.Context, oldOwner, newOwner string) error {
	if oldOwner == newOwner {
		return nil
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		// A fixed order, so two concurrent renames cannot deadlock.
		if err := lockOwner(ctx, tx, min(oldOwner, newOwner)); err != nil {
			return err
		}
		if err := lockOwner(ctx, tx, max(oldOwner, newOwner)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM piles t WHERE t.owner = $2 AND EXISTS (
				SELECT 1 FROM piles o WHERE o.owner = $1 AND (
					(o.key = '' AND t.key = '' AND lower(o.name) = lower(t.name)) OR
					(o.key <> '' AND o.key = t.key)))`,
			oldOwner, newOwner); err != nil {
			return fmt.Errorf("pgpiles: rename owner drop clashing piles: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE piles SET owner = $2 WHERE owner = $1`, oldOwner, newOwner); err != nil {
			return fmt.Errorf("pgpiles: rename owner: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE pile_items SET actor = $2 WHERE actor = $1`, oldOwner, newOwner); err != nil {
			return fmt.Errorf("pgpiles: rename actor: %w", err)
		}
		return nil
	})
}

// DeleteEntity drops items naming id.
func (s *Store) DeleteEntity(ctx context.Context, id string) error {
	if _, err := s.db.Exec(ctx, `DELETE FROM pile_items WHERE entity_id = $1`, id); err != nil {
		return fmt.Errorf("pgpiles: delete items: %w", err)
	}
	return nil
}

// DeleteOwner drops every pile owned by owner, whose items go with them
// through ON DELETE CASCADE, and clears owner as the actor of every item.
func (s *Store) DeleteOwner(ctx context.Context, owner string) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM piles WHERE owner = $1`, owner); err != nil {
			return fmt.Errorf("pgpiles: delete owned piles: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE pile_items SET actor = '' WHERE actor = $1`, owner); err != nil {
			return fmt.Errorf("pgpiles: clear actor: %w", err)
		}
		return nil
	})
}

// DeleteFace drops items naming exactly that face of id.
func (s *Store) DeleteFace(ctx context.Context, id string, face entity.Face) error {
	_, err := s.db.Exec(ctx, `DELETE FROM pile_items WHERE entity_id = $1 AND face = $2`, id, string(face))
	if err != nil {
		return fmt.Errorf("pgpiles: delete face: %w", err)
	}
	return nil
}

// querier is the read half of [DBTX], met by both the pool and a pgx.Tx.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ownedBy returns [piles.ErrNotFound] unless owner holds pile id.
func ownedBy(ctx context.Context, q querier, owner, id string) error {
	var one int
	err := q.QueryRow(ctx, `SELECT 1 FROM piles WHERE owner = $1 AND id = $2`, owner, id).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return piles.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("pgpiles: find pile: %w", err)
	}
	return nil
}

// inTx runs fn in a transaction, committing when it returns nil.
func (s *Store) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pgpiles: begin: %w", err)
	}
	// Rolls back unless Commit already succeeded, in which case it is a no-op.
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("pgpiles: commit: %w", err)
	}
	return nil
}

func split(refs []entity.Ref) (ids, faces []string) {
	ids, faces = make([]string, len(refs)), make([]string, len(refs))
	for i, r := range refs {
		ids[i], faces[i] = r.ID, string(r.Face)
	}
	return ids, faces
}

// MoveItem permutes the existing sequence numbers under the same owner lock
// as AddItems. Lock the item rows against concurrent removals too.
func (s *Store) MoveItem(ctx context.Context, owner, id string, m piles.Move) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, owner); err != nil {
			return err
		}
		var key string
		err := tx.QueryRow(ctx, `SELECT key FROM piles WHERE owner=$1 AND id=$2 FOR UPDATE`, owner, id).Scan(&key)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return piles.ErrNotFound
		case err != nil:
			return fmt.Errorf("pgpiles: lock pile: %w", err)
		case key != "":
			return piles.ErrLocked
		}
		rows, err := tx.Query(ctx, `SELECT entity_id, face, seq FROM pile_items WHERE pile_id=$1 ORDER BY seq DESC FOR UPDATE`, id)
		if err != nil {
			return fmt.Errorf("pgpiles: load order: %w", err)
		}
		defer rows.Close()
		var refs []entity.Ref
		var seq []int64
		for rows.Next() {
			var ref entity.Ref
			var pos int64
			if err = rows.Scan(&ref.ID, &ref.Face, &pos); err != nil {
				return fmt.Errorf("pgpiles: read order: %w", err)
			}
			refs = append(refs, ref)
			seq = append(seq, pos)
		}
		if err = rows.Err(); err != nil {
			return fmt.Errorf("pgpiles: read items: %w", err)
		}
		if moveErr := piles.Place(refs, func(r entity.Ref) entity.Ref { return r }, m); moveErr != nil {
			return moveErr
		}
		ids, faces := split(refs)
		_, err = tx.Exec(ctx, `UPDATE pile_items i SET seq=r.seq
   FROM unnest($2::text[], $3::text[], $4::bigint[]) AS r(entity_id, face, seq)
   WHERE i.pile_id=$1 AND i.entity_id=r.entity_id AND i.face=r.face AND i.seq<>r.seq`, id, ids, faces, seq)
		if err != nil {
			return fmt.Errorf("pgpiles: move item: %w", err)
		}
		return nil
	})
}
