package pgproposals

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// upkeep implements [proposals.Upkeep].
type upkeep struct{ db DBTX }

var _ proposals.Upkeep = (*upkeep)(nil)

type rowsQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// selectNaming selects the changesets that name any of the entities $1. It also
// finds an expired one that is still stored, because an erasure must.
const selectNaming = `
	SELECT c.doc FROM changesets c
	WHERE c.id IN (SELECT changeset_id FROM changeset_refs WHERE entity_id = ANY($1))
	ORDER BY c.id`

// loadDocs runs query, which selects only the doc column, with ids as $1.
func loadDocs(ctx context.Context, q rowsQuerier, query string, ids []string) ([]proposals.Changeset, error) {
	rows, err := q.Query(ctx, query, ids)
	if err != nil {
		return nil, fmt.Errorf("pgproposals: load for hook: %w", err)
	}
	raws, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		return nil, fmt.Errorf("pgproposals: load for hook: %w", err)
	}
	out := make([]proposals.Changeset, len(raws))
	for i, raw := range raws {
		if out[i], err = decode(raw); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// each applies fn to every changeset that names any of ids, in id order, and
// saves those it changed.
func (s *upkeep) each(ctx context.Context, ids []string, fn func(cs *proposals.Changeset) bool) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		all, err := loadDocs(ctx, tx, selectNaming+` FOR UPDATE`, ids)
		if err != nil {
			return err
		}
		for _, cs := range all {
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

// Prune implements [proposals.Upkeep.Prune].
func (s *upkeep) Prune(ctx context.Context, now time.Time) error {
	return prune(ctx, s.db, proposals.Instant(now))
}

// RenameEntity implements [proposals.Upkeep.RenameEntity].
func (s *upkeep) RenameEntity(ctx context.Context, from, to string, now time.Time) error {
	if err := proposals.CheckRename(from, to); err != nil {
		return err
	}
	return s.each(ctx, []string{from, to}, func(cs *proposals.Changeset) bool {
		return proposals.ApplyRename(cs, from, to, now)
	})
}

// MoveFaces implements [proposals.Upkeep.MoveFaces].
func (s *upkeep) MoveFaces(ctx context.Context, id string, moves map[entity.Face]entity.Face, now time.Time) error {
	if err := proposals.CheckMoveFaces(id, moves); err != nil {
		return err
	}
	return s.each(ctx, []string{id}, func(cs *proposals.Changeset) bool {
		return proposals.ApplyMoveFaces(cs, id, moves, now)
	})
}

// EraseEntity implements [proposals.Upkeep.EraseEntity].
func (s *upkeep) EraseEntity(ctx context.Context, ref entity.Ref, _ time.Time) (int, error) {
	if err := proposals.CheckEntityRef(ref); err != nil {
		return 0, err
	}
	n := 0
	err := s.each(ctx, []string{ref.ID}, proposals.Counted(&n, func(cs *proposals.Changeset) bool {
		return proposals.ApplyErase(cs, ref)
	}))
	return n, err
}

// CountErasable implements [proposals.Upkeep.CountErasable].
func (s *upkeep) CountErasable(ctx context.Context, ref entity.Ref, _ time.Time) (int, error) {
	if err := proposals.CheckEntityRef(ref); err != nil {
		return 0, err
	}
	all, err := loadDocs(ctx, s.db, selectNaming, []string{ref.ID})
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range all {
		if proposals.ApplyErase(&all[i], ref) {
			n++
		}
	}
	return n, nil
}

// EraseRelation implements [proposals.Upkeep.EraseRelation].
func (s *upkeep) EraseRelation(ctx context.Context, key entity.RelationKey, _ time.Time) (int, error) {
	if err := proposals.CheckRelationKey(key); err != nil {
		return 0, err
	}
	n := 0
	err := s.each(ctx, []string{key.From}, proposals.Counted(&n, func(cs *proposals.Changeset) bool {
		return proposals.ApplyEraseRelation(cs, key)
	}))
	return n, err
}

// storedRefsSQL reads one page of refs from changeset_refs_sweep_idx alone.
const storedRefsSQL = `
	SELECT DISTINCT entity_id, face FROM changeset_refs
	WHERE NOT own AND (entity_id, face) > ($1, $2)
	ORDER BY entity_id, face LIMIT $3`

// StoredRefs implements [proposals.Upkeep.StoredRefs].
func (s *upkeep) StoredRefs(ctx context.Context, after entity.Ref, limit int) ([]entity.Ref, error) {
	rows, err := s.db.Query(ctx, storedRefsSQL, after.ID, string(after.Face), proposals.ClampLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("pgproposals: stored refs: %w", err)
	}
	refs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (entity.Ref, error) {
		var ref entity.Ref
		scanErr := row.Scan(&ref.ID, (*string)(&ref.Face))
		return ref, scanErr
	})
	if err != nil {
		return nil, fmt.Errorf("pgproposals: stored refs: %w", err)
	}
	return refs, nil
}

// PurgeProposer implements [proposals.Upkeep.PurgeProposer].
func (s *upkeep) PurgeProposer(ctx context.Context, userKey string) (int, error) {
	if err := proposals.CheckUserKey(userKey); err != nil {
		return 0, err
	}
	n := 0
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`SELECT 1 FROM changesets WHERE proposer_user = $1 ORDER BY id FOR UPDATE`, userKey); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM changesets WHERE proposer_user = $1`, userKey)
		n = int(tag.RowsAffected())
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("pgproposals: purge proposer: %w", err)
	}
	return n, nil
}
