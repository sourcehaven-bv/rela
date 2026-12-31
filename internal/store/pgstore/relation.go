package pgstore

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/reconcile"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/storeutil"
)

// --- RelationReader ---

// getRelationSQL reads one relation row in scanRelation's column order. Its
// arguments are from, type, to and the tail face.
const getRelationSQL = `SELECT from_id, from_face, rel_type, to_id, properties, content, updated_at
	FROM relations WHERE from_id = $1 AND rel_type = $2 AND to_id = $3 AND from_face = $4`

// GetRelation returns the relation at k, tail included, or
// store.ErrNotFound.
func (s relationReader) GetRelation(ctx context.Context, k entity.RelationKey) (*entity.Relation, error) {
	r, err := scanRelation(s.db.QueryRow(ctx, getRelationSQL, k.From, k.Type, k.To, string(k.FromFace)))
	if errors.Is(err, pgx.ErrNoRows) {
		r, err = revealedRelation(ctx, s.session, k)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

// ListRelations iterates relations matching q in stable key order, one
// keyset page at a time (see defaultIteratorPageSize), then the revealed
// soft-deleted ones. Cursor and Limit are ignored (per the RelationReader
// contract).
func (s relationReader) ListRelations(ctx context.Context, q store.RelationQuery) iter.Seq2[*entity.Relation, error] {
	plan := idBatchPage(max(len(q.EntityIDs), len(q.PeerIDs)), len(q.EntityIDs)+len(q.PeerIDs))
	live := pagedSeq(func(after *relationKey) ([]*entity.Relation, *relationKey, error) {
		sql, args := buildRelationListSQL(q, after)
		return queryPage(ctx, s.db, sql, args, plan, scanRelation, keyOfRelation)
	})
	return func(yield func(*entity.Relation, error) bool) {
		for r, err := range live {
			if !yield(r, err) || err != nil {
				return
			}
		}
		revealed, revealErr := revealedRelations(ctx, s.session, q)
		if revealErr != nil {
			yield(nil, revealErr)
			return
		}
		for _, r := range revealed {
			if !yield(r, nil) {
				return
			}
		}
	}
}

// ListRelationsPage returns a page of relations using a keyset cursor over the
// composite key rendered as "from--type--to".
func (s relationReader) ListRelationsPage(
	ctx context.Context, q store.RelationQuery,
) (store.Page[*entity.Relation], error) {
	cursorKey, err := storeutil.DecodeCursor(q.Cursor)
	if err != nil {
		return store.Page[*entity.Relation]{}, err
	}

	fetch := q.Limit
	if fetch > 0 {
		fetch++
	}
	sql, args := buildRelationListSQL(q, parseRelationCursor(cursorKey))
	if fetch > 0 {
		sql += fmt.Sprintf(" LIMIT %d", fetch)
	}

	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return store.Page[*entity.Relation]{}, err
	}
	defer rows.Close()

	items := make([]*entity.Relation, 0)
	for rows.Next() {
		r, err := scanRelation(rows)
		if err != nil {
			return store.Page[*entity.Relation]{}, err
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return store.Page[*entity.Relation]{}, err
	}

	var next string
	if q.Limit > 0 && len(items) > q.Limit {
		last := items[q.Limit-1]
		items = items[:q.Limit]
		next = storeutil.EncodeCursor(last.Key())
	}
	return store.Page[*entity.Relation]{Items: items, NextCursor: next}, nil
}

// CountRelations counts relations matching q.
func (s relationReader) CountRelations(ctx context.Context, q store.RelationQuery) (int, error) {
	where, args := relationWhere(q, nil)
	sql := "SELECT count(*) FROM relations" + where
	var n int
	if err := s.db.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// --- RelationWriter ---

// CreateRelation inserts a new relation at k. Returns store.ErrConflict if
// the key, tail included, already exists.
//
//archplan:sink=write
func (s relationWriter) CreateRelation(
	ctx context.Context, k entity.RelationKey, data *store.RelationData,
) (*entity.Relation, error) {
	for _, id := range []string{k.From, k.To} {
		if err := validateID(id); err != nil {
			return nil, err
		}
	}
	if err := storeutil.ValidateRelationType(k.Type); err != nil {
		return nil, err
	}
	var props map[string]any
	content := ""
	if data != nil {
		content = data.Content
		props = data.Properties
	}
	rawProps, err := marshalProps(props)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	editorUser, editorTool := store.AttributionColumns(ctx)
	const q = `
		INSERT INTO relations (from_id, from_face, rel_type, to_id, properties, content, updated_at,
		                       last_edited_by_user, last_edited_by_tool, proposal,
		                       element_hash, element_fp0, element_fp1, element_fp2, element_fp3)
		VALUES ($1, $2, $3, $4, $5, $6, now(), $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (from_id, from_face, rel_type, to_id) DO NOTHING
		RETURNING from_id, from_face, rel_type, to_id, properties, content, updated_at`
	readProps, err := unmarshalProps(rawProps)
	if err != nil {
		return nil, fmt.Errorf("pgstore: element of %s: %w", k, err)
	}
	el := reconcile.RelationRowColumns(k, readProps, content)
	r, err := scanRelation(tx.QueryRow(ctx, q, append([]any{k.From, string(k.FromFace), k.Type, k.To, rawProps, content,
		editorUser, editorTool, store.ProposalFrom(ctx).Column()}, reconcile.ColumnArgs(el)...)...))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrConflict
	}
	if err != nil {
		return nil, err
	}

	ev := store.Event{Op: store.EventRelationCreated, RelationType: k.Type, From: k.From, To: k.To, Face: k.FromFace}
	s.notify(ctx, tx, ev)
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	s.emit(ev)
	return r, nil
}

// UpdateRelation overwrites the data of the edge at k, tail included
// (BUG-64MU2Q). Returns store.ErrNotFound if it does not exist. Nil
// data.Properties clears the property set.
//
//archplan:sink=write
func (s relationWriter) UpdateRelation(
	ctx context.Context, k entity.RelationKey, data store.RelationData,
) (*entity.Relation, error) {
	rawProps, err := marshalProps(data.Properties)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	editorUser, editorTool := store.AttributionColumns(ctx)
	const q = `
		UPDATE relations
		SET properties = $4, content = $5, updated_at = now(), seq = nextval('rela_seq'),
		    last_edited_by_user = $6, last_edited_by_tool = $7,
		    proposal = $9,
		    element_hash = $10, element_fp0 = $11, element_fp1 = $12, element_fp2 = $13, element_fp3 = $14
		WHERE from_id = $1 AND rel_type = $2 AND to_id = $3 AND from_face = $8
		RETURNING from_id, from_face, rel_type, to_id, properties, content, updated_at, element_hash IS NULL`
	readProps, err := unmarshalProps(rawProps)
	if err != nil {
		return nil, fmt.Errorf("pgstore: element of %s: %w", k, err)
	}
	el := reconcile.RelationRowColumns(k, readProps, data.Content)
	var cleared bool
	r, err := scanRelation(rowPlus{tx.QueryRow(ctx, q, append([]any{k.From, k.Type, k.To, rawProps, data.Content,
		editorUser, editorTool, string(k.FromFace), store.ProposalFrom(ctx).Column()},
		reconcile.ColumnArgs(el)...)...), []any{&cleared}})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if cleared {
		// Same canonical hash as before; see updateEntityIf.
		if _, _, err := fillRelationElements(ctx, tx, relationRowScope(k), 0); err != nil {
			return nil, err
		}
	}

	ev := store.Event{
		Op: store.EventRelationUpdated, RelationType: k.Type, From: k.From, To: k.To, Face: k.FromFace,
	}
	s.notify(ctx, tx, ev)
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	s.emit(ev)
	return r, nil
}

// DeleteRelation removes the edge at k, tail included (TKT-C1XUA8).
// Returns store.ErrNotFound if absent.
//
//archplan:sink=write
func (s relationWriter) DeleteRelation(ctx context.Context, k entity.RelationKey) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	const q = `DELETE FROM relations
	           WHERE from_id = $1 AND rel_type = $2 AND to_id = $3 AND from_face = $4`
	tag, err := tx.Exec(ctx, q, k.From, k.Type, k.To, string(k.FromFace))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}

	// Record a tombstone in the same tx so the change-feed catch-up can report
	// the removal after the live row is gone.
	if err := writeRelationTombstone(ctx, tx, k.From, k.FromFace, k.Type, k.To); err != nil {
		return err
	}

	ev := store.Event{
		Op: store.EventRelationDeleted, RelationType: k.Type,
		From: k.From, To: k.To, Face: k.FromFace,
	}
	s.notify(ctx, tx, ev)
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	s.emit(ev)
	return nil
}

// --- row scanning + query building ---

func scanRelation(row scanner) (*entity.Relation, error) {
	var (
		from, fp, relType, to, content string
		props                          []byte
		updatedAt                      time.Time
	)
	if err := row.Scan(&from, &fp, &relType, &to, &props, &content, &updatedAt); err != nil {
		return nil, err
	}
	r := entity.NewRelation(from, relType, to)
	r.FromFace = entity.Face(fp)
	r.Content = content
	r.UpdatedAt = updatedAt
	var err error
	if r.Properties, err = unmarshalProps(props); err != nil {
		return nil, err
	}
	return r, nil
}

// scanRelations runs a query (within a tx or on the pool) and collects all
// matching relations. Used by cascade delete.
func scanRelations(ctx context.Context, db DBTX, sql string, args ...any) ([]*entity.Relation, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*entity.Relation
	for rows.Next() {
		r, err := scanRelation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// buildRelationListSQL builds SELECT + WHERE + ORDER BY for relation listings.
// Order is by the composite key (from_id, rel_type, to_id), which equals the
// "from--type--to" Key() ordering used for cursors. after, when non-nil,
// resumes after that key.
func buildRelationListSQL(q store.RelationQuery, after *relationKey) (sql string, args []any) {
	where, args := relationWhere(q, after)
	sql = `SELECT from_id, from_face, rel_type, to_id, properties, content, updated_at FROM relations` +
		where + ` ORDER BY from_id ASC, from_face ASC, rel_type ASC, to_id ASC`
	return sql, args
}

func relationWhere(q store.RelationQuery, after *relationKey) (where string, args []any) {
	var conds []string
	add := func(cond string, val any) {
		args = append(args, val)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	// nil = unfiltered (all tails — today's behavior for faceless
	// projects); non-nil matches the tail by equality, the zero face
	// selecting default-tail edges only. Mirrors storeutil.MatchRelation
	// — the storetest States suite keeps the two implementations from
	// drifting (TKT-DOFYR1).
	if q.FromFace != nil {
		add("from_face = $%d", string(*q.FromFace))
	}
	if q.Type != "" {
		add("rel_type = $%d", q.Type)
	}
	if q.From != "" {
		add("from_id = $%d", q.From)
	}
	if q.To != "" {
		add("to_id = $%d", q.To)
	}
	if q.EntityID != "" {
		switch q.Direction {
		case store.DirectionOutgoing:
			add("from_id = $%d", q.EntityID)
		case store.DirectionIncoming:
			add("to_id = $%d", q.EntityID)
		default: // DirectionBoth
			args = append(args, q.EntityID)
			conds = append(conds, fmt.Sprintf("(from_id = $%d OR to_id = $%d)", len(args), len(args)))
		}
	}
	if q.EntityIDs != nil {
		// The explicit ::text[] cast keeps an EMPTY slice a valid, never-
		// matching predicate rather than an "unknown array type" error, so
		// nil-vs-empty keeps its documented meaning.
		switch q.Direction {
		case store.DirectionOutgoing:
			add("from_id = ANY($%d::text[])", q.EntityIDs)
		case store.DirectionIncoming:
			add("to_id = ANY($%d::text[])", q.EntityIDs)
		default: // DirectionBoth
			args = append(args, q.EntityIDs)
			conds = append(conds, fmt.Sprintf("(from_id = ANY($%d::text[]) OR to_id = ANY($%d::text[]))",
				len(args), len(args)))
		}
	}
	if q.PeerIDs != nil {
		// The other endpoint; see store.RelationQuery.PeerIDs.
		switch q.Direction {
		case store.DirectionOutgoing:
			add("to_id = ANY($%d::text[])", q.PeerIDs)
		case store.DirectionIncoming:
			add("from_id = ANY($%d::text[])", q.PeerIDs)
		default: // DirectionBoth
			args = append(args, q.PeerIDs)
			conds = append(conds, fmt.Sprintf("(from_id = ANY($%d::text[]) OR to_id = ANY($%d::text[]))",
				len(args), len(args)))
		}
	}
	if after != nil {
		args = append(args, after.from, string(after.fromFace), after.relType, after.to)
		n := len(args)
		// Row-value comparison gives a correct keyset over the composite key.
		conds = append(conds, fmt.Sprintf("(from_id, from_face, rel_type, to_id) > ($%d, $%d, $%d, $%d)",
			n-3, n-2, n-1, n))
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// relationKey is a relation's keyset key, in ORDER BY column order.
type relationKey struct {
	from     string
	fromFace entity.Face
	relType  string
	to       string
}

func keyOfRelation(r *entity.Relation) relationKey {
	return relationKey{from: r.From, fromFace: r.FromFace, relType: r.Type, to: r.To}
}

// parseRelationCursor reads an external page cursor. An unparseable cursor
// genuinely RESTARTS (nil); see parseStateCursor.
func parseRelationCursor(cursor string) *relationKey {
	if cursor == "" {
		return nil
	}
	from, fp, relType, to, ok := splitRelationKey(cursor)
	if !ok {
		return nil
	}
	return &relationKey{from: from, fromFace: fp, relType: relType, to: to}
}

// splitRelationKey reverses entity.Relation.Key()
// ("from[@face]--type--to"). The store rejects IDs, faces, and
// relation types containing "--", so the split is unambiguous; the FROM
// slot parses through the codec to recover the tail face
// (TKT-DOFYR1). ok=false for a key whose FROM slot the codec rejects —
// the caller omits the keyset and restarts the page.
func splitRelationKey(key string) (from string, fp entity.Face, relType, to string, ok bool) {
	parts := strings.SplitN(key, "--", 3)
	id, p, err := entity.ParseStateRef(parts[0])
	if err != nil {
		return "", "", "", "", false
	}
	from, fp = id, p
	switch len(parts) {
	case 3:
		return from, fp, parts[1], parts[2], true
	case 2:
		return from, fp, parts[1], "", true
	default:
		return from, fp, "", "", true
	}
}
