// Package pgproposals is the PostgreSQL-backed [proposals.Store].
//
// A changeset is one row (migrations 0056 and 0059) holding the whole changeset as
// JSONB, with the columns its queries filter on beside it, and one
// changeset_refs row per entity id its ops reference. Every write loads the
// row FOR UPDATE, applies one of the proposals.Apply functions and writes the
// row and its refs back in the same transaction, so the rules are the ones
// the KV backend runs.
//
// # Locks
//
// Create locks the single changeset_counters row first; that serializes the
// caps. Every write first prunes expired rows with SKIP LOCKED, so it never
// waits on a row another write holds. A write to one changeset locks that row
// only, and an append that creates entities with generated ids then locks the
// counter row too. Discard deletes its row without the counter row, as prune
// does. So a write that holds the counter row must never wait for a
// changeset row, or two writes wait on each other; Create does not. The entity
// hooks lock the rows they change in id order and never take the counter row.
//
// The document is stored as bytes, not JSONB, so a value comes back exactly
// as it was proposed: JSONB would reorder keys and change its size.
//
// A hook finds changesets through changeset_refs in one statement. An append
// that commits while that statement runs can add a reference the hook does
// not see. So internal/proposer looks at the entity again after its append, and
// takes the op out when the entity is gone or changed.
//
// This package does not depend on internal/store; a changeset is not graph
// content. It shares the store's connection pool, injected by the
// composition root.
package pgproposals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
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

// Store is the PostgreSQL changeset backend.
type Store struct {
	db DBTX
}

var _ proposals.Store = (*Store)(nil)

// New constructs a Store over db.
//
// Nil: rejected, so a wiring mistake fails at construction rather than at the
// first proposal.
func New(db DBTX) (*Store, error) {
	if db == nil {
		return nil, errors.New("pgproposals: New requires a database handle")
	}
	return &Store{db: db}, nil
}

// Close implements [proposals.Store.Close]; the pool belongs to the caller.
func (s *Store) Close() error { return nil }

func (s *Store) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.db, fn)
}

const uniqueViolation = "23505"

// Create implements [proposals.Store.Create].
func (s *Store) Create(ctx context.Context, cs proposals.Changeset, now time.Time) (proposals.Changeset, error) {
	if err := proposals.CheckChangeset(cs, now); err != nil {
		return proposals.Changeset{}, err
	}
	now = proposals.Instant(now)
	cs.Status = proposals.StatusOpen
	cs.Created, cs.Updated, cs.Expires = now, now, proposals.Instant(cs.Expires)
	cs.Ops, cs.Revision = []proposals.Op{}, 1
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var created int64
		if err := tx.QueryRow(ctx, `SELECT created FROM changeset_counters FOR UPDATE`).Scan(&created); err != nil {
			return fmt.Errorf("pgproposals: lock counters: %w", err)
		}
		if err := prune(ctx, tx, now); err != nil {
			return err
		}
		if err := checkCaps(ctx, tx, cs, now); err != nil {
			return err
		}
		if err := insert(ctx, tx, cs); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE changeset_counters SET created = created + 1`)
		return err
	})
	if err != nil {
		return proposals.Changeset{}, err
	}
	return cs, nil
}

// prune removes expired changesets that no other transaction holds.
func prune(ctx context.Context, tx pgx.Tx, now time.Time) error {
	if _, err := tx.Exec(ctx, `
		DELETE FROM changesets WHERE id IN (
			SELECT id FROM changesets WHERE expires_at <= $1 FOR UPDATE SKIP LOCKED)`, now); err != nil {
		return fmt.Errorf("pgproposals: prune: %w", err)
	}
	return nil
}

// statusesWhere returns the statuses that satisfy ok, so the SQL counts what
// the Go predicates of [proposals.Status] say.
func statusesWhere(ok func(proposals.Status) bool) []string {
	var out []string
	for _, st := range proposals.Statuses() {
		if ok(st) {
			out = append(out, string(st))
		}
	}
	return out
}

func checkCaps(ctx context.Context, tx pgx.Tx, cs proposals.Changeset, now time.Time) error {
	u, taken, err := countUsage(ctx, tx, cs.Proposer, cs.Source, cs.ID, now)
	if err != nil {
		return err
	}
	if taken {
		return proposals.ErrConflict
	}
	return u.Check()
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// countUsage counts what [proposals.CountUsage] counts, and reports whether a
// live changeset has the given id.
func countUsage(
	ctx context.Context, q rowQuerier, p proposals.Proposer, source, id string, now time.Time,
) (u proposals.Usage, taken bool, err error) {
	err = q.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE proposer_identity = $1 AND source = $2 AND status = ANY($4)),
		       count(*) FILTER (WHERE proposer_identity = $1 AND status = ANY($5)),
		       count(*) FILTER (WHERE proposer_user = $7 AND status = ANY($5)
		                          AND NOT starts_with(source, $8) AND NOT starts_with($2, $8)),
		       count(*),
		       coalesce(bool_or(id = $6), false)
		FROM changesets WHERE expires_at > $3`,
		p.Identity, source, now,
		statusesWhere(proposals.Status.Live), statusesWhere(proposals.Status.Undecided), id,
		p.UserKey, proposals.SchedulePrefix,
	).Scan(&u.PerSource, &u.PerIdentity, &u.PerUser, &u.Total, &taken)
	if err != nil {
		return proposals.Usage{}, false, fmt.Errorf("pgproposals: count: %w", err)
	}
	return u, taken, nil
}

// Usage implements [proposals.Store.Usage].
func (s *Store) Usage(
	ctx context.Context, p proposals.Proposer, source string, now time.Time,
) (proposals.Usage, error) {
	u, _, err := countUsage(ctx, s.db, p, source, "", proposals.Instant(now))
	return u, err
}

func insert(ctx context.Context, tx pgx.Tx, cs proposals.Changeset) error {
	doc, summary, err := encode(cs)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO changesets
		  (id, proposer_identity, proposer_user, source, status, created_at, expires_at, doc, summary)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		cs.ID, cs.Proposer.Identity, cs.Proposer.UserKey, cs.Source, string(cs.Status),
		cs.Created, cs.Expires, doc, summary)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return proposals.ErrConflict
	}
	if err != nil {
		return fmt.Errorf("pgproposals: insert: %w", err)
	}
	return nil
}

// encode returns the doc and summary columns of cs.
func encode(cs proposals.Changeset) (doc, summary []byte, err error) {
	doc, err = proposals.Encode(cs)
	if err != nil {
		return nil, nil, fmt.Errorf("pgproposals: encode: %w", err)
	}
	reduced := cs
	reduced.Ops = make([]proposals.Op, len(cs.Ops))
	for i, op := range cs.Ops {
		reduced.Ops[i] = proposals.Op{Seq: op.Seq, Kind: op.Kind, State: op.State, ClaimUntil: op.ClaimUntil}
	}
	summary, err = proposals.Encode(reduced)
	if err != nil {
		return nil, nil, fmt.Errorf("pgproposals: encode summary: %w", err)
	}
	return doc, summary, nil
}

func decode(raw []byte) (proposals.Changeset, error) {
	var cs proposals.Changeset
	if err := json.Unmarshal(raw, &cs); err != nil {
		return proposals.Changeset{}, fmt.Errorf("pgproposals: decode: %w", err)
	}
	return cs, nil
}

// save writes cs back over its row and rewrites its refs.
func save(ctx context.Context, tx pgx.Tx, cs proposals.Changeset) error {
	doc, summary, err := encode(cs)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE changesets SET status = $2, expires_at = $3, doc = $4, summary = $5 WHERE id = $1`,
		cs.ID, string(cs.Status), cs.Expires, doc, summary); err != nil {
		return fmt.Errorf("pgproposals: update: %w", err)
	}
	return writeRefs(ctx, tx, cs)
}

func writeRefs(ctx context.Context, tx pgx.Tx, cs proposals.Changeset) error {
	if _, err := tx.Exec(ctx, `DELETE FROM changeset_refs WHERE changeset_id = $1`, cs.ID); err != nil {
		return fmt.Errorf("pgproposals: clear refs: %w", err)
	}
	refs := proposals.EntityRefs(cs)
	if len(refs) == 0 {
		return nil
	}
	ids := make([]string, 0, len(refs))
	undecided := make([]bool, 0, len(refs))
	reserves := make([]bool, 0, len(refs))
	reserved := proposals.ReservedIDs(cs)
	for id, u := range refs {
		ids = append(ids, id)
		undecided = append(undecided, u)
		reserves = append(reserves, slices.Contains(reserved, id))
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO changeset_refs (changeset_id, entity_id, undecided, reserves)
		SELECT $1, e, u, r FROM unnest($2::text[], $3::bool[], $4::bool[]) AS t(e, u, r)`,
		cs.ID, ids, undecided, reserves); err != nil {
		return fmt.Errorf("pgproposals: write refs: %w", err)
	}
	return nil
}

// mutate applies fn to the live changeset id under its row lock.
func (s *Store) mutate(
	ctx context.Context, id string, now time.Time, fn func(cs *proposals.Changeset) error,
) (proposals.Changeset, error) {
	return s.mutateTx(ctx, id, now, func(_ pgx.Tx, cs *proposals.Changeset) error { return fn(cs) })
}

// mutateTx is mutate for a change that also reads other rows.
func (s *Store) mutateTx(
	ctx context.Context, id string, now time.Time, fn func(tx pgx.Tx, cs *proposals.Changeset) error,
) (proposals.Changeset, error) {
	now = proposals.Instant(now)
	var out proposals.Changeset
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		cs, err := lockLive(ctx, tx, id, now)
		if err != nil {
			return err
		}
		if err := fn(tx, &cs); err != nil {
			return err
		}
		out = cs
		return save(ctx, tx, cs)
	})
	return out, err
}

// lockLive prunes, and loads the live changeset id under its row lock.
func lockLive(ctx context.Context, tx pgx.Tx, id string, now time.Time) (proposals.Changeset, error) {
	if err := prune(ctx, tx, now); err != nil {
		return proposals.Changeset{}, err
	}
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT doc FROM changesets WHERE id = $1 AND expires_at > $2 FOR UPDATE`,
		id, now).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return proposals.Changeset{}, proposals.ErrNotFound
	}
	if err != nil {
		return proposals.Changeset{}, fmt.Errorf("pgproposals: load: %w", err)
	}
	return decode(raw)
}

// each applies fn to every changeset that references any of ids, in id order,
// and saves those it changed. It prunes first, so it reaches only live
// changesets unless withExpired, which a purge needs.
func (s *Store) each(
	ctx context.Context, ids []string, now time.Time, withExpired bool, fn func(cs *proposals.Changeset) bool,
) error {
	now = proposals.Instant(now)
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if !withExpired {
			if err := prune(ctx, tx, now); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `
			SELECT c.doc FROM changesets c
			WHERE c.id IN (SELECT changeset_id FROM changeset_refs WHERE entity_id = ANY($1))
			  AND ($2 OR c.expires_at > $3)
			ORDER BY c.id FOR UPDATE`, ids, withExpired, now)
		if err != nil {
			return fmt.Errorf("pgproposals: load for hook: %w", err)
		}
		raws, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
		if err != nil {
			return fmt.Errorf("pgproposals: load for hook: %w", err)
		}
		for _, raw := range raws {
			cs, err := decode(raw)
			if err != nil {
				return err
			}
			if !fn(&cs) {
				continue
			}
			if err := save(ctx, tx, cs); err != nil {
				return err
			}
		}
		return nil
	})
}

// Append implements [proposals.Store.Append].
func (s *Store) Append(
	ctx context.Context, id string, p proposals.Proposer, source string, revision int64, ops []proposals.Op,
	now time.Time,
) (proposals.Changeset, error) {
	if err := proposals.CheckOps(ops); err != nil {
		return proposals.Changeset{}, err
	}
	return s.mutateTx(ctx, id, now, func(tx pgx.Tx, cs *proposals.Changeset) error {
		if err := proposals.ApplyAppend(cs, p, source, revision, ops, now); err != nil {
			return err
		}
		return checkAppendIDs(ctx, tx, ops, now)
	})
}

// RemoveLast implements [proposals.Store.RemoveLast].
func (s *Store) RemoveLast(
	ctx context.Context, id string, p proposals.Proposer, source string, revision int64, seq int, now time.Time,
) (proposals.Changeset, error) {
	return s.mutate(ctx, id, now, func(cs *proposals.Changeset) error {
		return proposals.ApplyRemoveLast(cs, p, source, revision, seq, now)
	})
}

// Discard implements [proposals.Store.Discard].
func (s *Store) Discard(ctx context.Context, id string, p proposals.Proposer, source string, now time.Time) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		cs, err := lockLive(ctx, tx, id, proposals.Instant(now))
		if err != nil {
			return err
		}
		if err := proposals.CheckDiscard(cs, p, source); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM changesets WHERE id = $1`, id); err != nil {
			return fmt.Errorf("pgproposals: discard: %w", err)
		}
		return nil
	})
}

// checkAppendIDs refuses creates whose id another proposal holds. The counter
// row serializes it, so two appends cannot both find one id free. Create locks
// that row too, but never waits for a changeset row while it holds it.
func checkAppendIDs(ctx context.Context, tx pgx.Tx, ops []proposals.Op, now time.Time) error {
	ids := proposals.GeneratedIDs(ops)
	if len(ids) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM changeset_counters FOR UPDATE`); err != nil {
		return fmt.Errorf("pgproposals: lock: %w", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT r.entity_id FROM changeset_refs r JOIN changesets c ON c.id = r.changeset_id
		WHERE r.reserves AND c.expires_at > $2
		  AND lower(r.entity_id) IN (SELECT lower(i) FROM unnest($1::text[]) AS t(i))`, ids, now)
	if err != nil {
		return fmt.Errorf("pgproposals: reserved ids: %w", err)
	}
	reserved, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("pgproposals: reserved ids: %w", err)
	}
	return proposals.CheckAppendIDs(ops, reserved)
}

// maxIDDigits is the length of [proposals.MaxReservedNumber].
const maxIDDigits = 18

// highestReservedSQL finds the highest reserved id of a prefix. The order is
// numeric: more digits first, then the digits themselves. The range is that of
// pgstore's highest-id query: "." is the byte after "-".
const highestReservedSQL = `
	SELECT r.entity_id
	FROM changeset_refs r
	JOIN changesets c ON c.id = r.changeset_id,
	LATERAL (SELECT substr(r.entity_id, char_length($1) + 1) AS digits) d
	WHERE r.reserves AND c.expires_at > $2
	  AND lower(r.entity_id) >= lower($1) AND lower(r.entity_id) < lower($4)
	  AND d.digits ~ '^[0-9]+$' AND length(ltrim(d.digits, '0')) <= $3
	ORDER BY length(ltrim(d.digits, '0')) DESC, ltrim(d.digits, '0') COLLATE "C" DESC
	LIMIT 1`

// HighestReserved implements [proposals.Store.HighestReserved].
func (s *Store) HighestReserved(ctx context.Context, prefix string, now time.Time) (int, error) {
	prefix = strings.TrimSuffix(prefix, "-") + "-"
	var id string
	err := s.db.QueryRow(ctx, highestReservedSQL,
		prefix, proposals.Instant(now), maxIDDigits, strings.TrimSuffix(prefix, "-")+".").Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("pgproposals: highest reserved id: %w", err)
	}
	n, _ := entity.SequentialNumber(id, prefix)
	return n, nil
}

// Get implements [proposals.Store.Get].
func (s *Store) Get(ctx context.Context, id string, now time.Time) (proposals.Changeset, error) {
	var raw []byte
	err := s.db.QueryRow(ctx, `SELECT doc FROM changesets WHERE id = $1 AND expires_at > $2`,
		id, proposals.Instant(now)).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return proposals.Changeset{}, proposals.ErrNotFound
	}
	if err != nil {
		return proposals.Changeset{}, fmt.Errorf("pgproposals: get: %w", err)
	}
	return decode(raw)
}

// List implements [proposals.Store.List].
func (s *Store) List(
	ctx context.Context, f proposals.Filter, pg proposals.Page, now time.Time,
) ([]proposals.Summary, string, error) {
	after, hasAfter, err := proposals.DecodeCursor(pg.After)
	if err != nil {
		return nil, "", err
	}
	limit := proposals.ClampLimit(pg.Limit)
	statuses := make([]string, len(f.Statuses))
	for i, st := range f.Statuses {
		statuses[i] = string(st)
	}
	rows, err := s.db.Query(ctx, `
		SELECT summary FROM changesets c
		WHERE expires_at > $1
		  AND ($2 = '' OR proposer_identity = $2)
		  AND ($9 = '' OR source = $9)
		  AND (cardinality($3::text[]) = 0 OR status = ANY($3))
		  AND ($4 = '' OR EXISTS (
		        SELECT 1 FROM changeset_refs r WHERE r.changeset_id = c.id AND r.entity_id = $4 AND r.undecided))
		  AND (NOT $5 OR (created_at, id) < ($6, $7))
		ORDER BY created_at DESC, id DESC
		LIMIT $8`,
		proposals.Instant(now), f.Proposer, statuses, f.Entity, hasAfter, after.Created, after.ID, limit+1,
		f.Source)
	if err != nil {
		return nil, "", fmt.Errorf("pgproposals: list: %w", err)
	}
	raws, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		return nil, "", fmt.Errorf("pgproposals: list: %w", err)
	}
	out := make([]proposals.Summary, 0, min(len(raws), limit))
	for _, raw := range raws[:min(len(raws), limit)] {
		cs, err := decode(raw)
		if err != nil {
			return nil, "", err
		}
		out = append(out, cs.Summarize(now))
	}
	if len(raws) <= limit {
		return out, "", nil
	}
	last := out[len(out)-1]
	return out, proposals.Cursor{Created: last.Created, ID: last.ID}.Encode(), nil
}

// Transition implements [proposals.Store.Transition].
func (s *Store) Transition(
	ctx context.Context, id string, p proposals.Proposer, from []proposals.Status, to proposals.Status,
	expires, now time.Time,
) (proposals.Changeset, error) {
	return s.mutate(ctx, id, now, func(cs *proposals.Changeset) error {
		return proposals.ApplyTransition(cs, p, from, to, expires, now)
	})
}

// ClaimOps implements [proposals.Store.ClaimOps].
func (s *Store) ClaimOps(
	ctx context.Context, id string, c proposals.Claim, now time.Time,
) (proposals.Changeset, error) {
	if err := proposals.CheckClaim(c, now); err != nil {
		return proposals.Changeset{}, err
	}
	return s.mutate(ctx, id, now, func(cs *proposals.Changeset) error {
		return proposals.ApplyClaim(cs, c, now)
	})
}

// CompleteOps implements [proposals.Store.CompleteOps].
func (s *Store) CompleteOps(
	ctx context.Context, id, token string, rs []proposals.Result, expires, now time.Time,
) (proposals.Changeset, error) {
	return s.mutate(ctx, id, now, func(cs *proposals.Changeset) error {
		return proposals.ApplyComplete(cs, token, rs, expires, now)
	})
}

// ReleaseOps implements [proposals.Store.ReleaseOps].
func (s *Store) ReleaseOps(ctx context.Context, id, token string, now time.Time) error {
	if err := proposals.CheckToken(token); err != nil {
		return err
	}
	_, err := s.mutate(ctx, id, now, func(cs *proposals.Changeset) error {
		_, err := proposals.ApplyRelease(cs, token, now)
		return err
	})
	return err
}

// RejectOps implements [proposals.Store.RejectOps].
func (s *Store) RejectOps(
	ctx context.Context, id string, seqs []int, by string, expires, now time.Time,
) (proposals.Changeset, error) {
	return s.mutate(ctx, id, now, func(cs *proposals.Changeset) error {
		return proposals.ApplyReject(cs, seqs, by, expires, now)
	})
}

// EditOp implements [proposals.Store.EditOp].
func (s *Store) EditOp(
	ctx context.Context, id string, seq int, vs []proposals.Value, body *string, by string, now time.Time,
) (proposals.Changeset, error) {
	return s.mutate(ctx, id, now, func(cs *proposals.Changeset) error {
		return proposals.ApplyEdit(cs, seq, vs, body, by, now)
	})
}

// RenameEntity implements [proposals.Store.RenameEntity].
func (s *Store) RenameEntity(ctx context.Context, from, to string, now time.Time) error {
	if err := proposals.CheckRename(from, to); err != nil {
		return err
	}
	return s.each(ctx, []string{from, to}, now, false, func(cs *proposals.Changeset) bool {
		return proposals.ApplyRename(cs, from, to, now)
	})
}

// MarkStale implements [proposals.Store.MarkStale].
func (s *Store) MarkStale(ctx context.Context, id string, now time.Time) error {
	if err := proposals.CheckEntityID(id); err != nil {
		return err
	}
	return s.each(ctx, []string{id}, now, false, func(cs *proposals.Changeset) bool {
		return proposals.ApplyMarkStale(cs, id, now)
	})
}

// PurgeEntity implements [proposals.Store.PurgeEntity]. It reaches expired
// changesets too, because their content must go as well.
func (s *Store) PurgeEntity(ctx context.Context, id string, now time.Time) error {
	if err := proposals.CheckEntityID(id); err != nil {
		return err
	}
	return s.each(ctx, []string{id}, now, true, func(cs *proposals.Changeset) bool {
		return proposals.ApplyPurge(cs, id, now)
	})
}

// PurgeProposer implements [proposals.Store.PurgeProposer].
func (s *Store) PurgeProposer(ctx context.Context, userKey string) error {
	if err := proposals.CheckUserKey(userKey); err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, `DELETE FROM changesets WHERE proposer_user = $1`, userKey); err != nil {
		return fmt.Errorf("pgproposals: purge proposer: %w", err)
	}
	return nil
}
