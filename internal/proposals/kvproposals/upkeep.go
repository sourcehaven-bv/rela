package kvproposals

import (
	"context"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// upkeep implements [proposals.Upkeep].
type upkeep struct{ documents }

var _ proposals.Upkeep = (*upkeep)(nil)

// each applies fn to every live changeset and writes back those it changed. It
// drops the expired ones, and leaves the document alone when there is nothing to
// write.
func (s *upkeep) each(ctx context.Context, now time.Time, fn func(cs *proposals.Changeset) bool) error {
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	d, err := s.load(ctx)
	if err != nil {
		return err
	}
	live, changed := liveOnly(d.Changesets, now), 0
	for i := range live {
		cs := cloneChangeset(live[i])
		if fn(&cs) {
			live[i] = cs
			changed++
		}
	}
	if changed == 0 && len(live) == len(d.Changesets) {
		return nil
	}
	d.Changesets = live
	return s.flush(ctx, d)
}

// Prune implements [proposals.Upkeep.Prune].
func (s *upkeep) Prune(ctx context.Context, now time.Time) error {
	return s.each(ctx, now, func(*proposals.Changeset) bool { return false })
}

// RenameEntity implements [proposals.Upkeep.RenameEntity].
func (s *upkeep) RenameEntity(ctx context.Context, from, to string, now time.Time) error {
	if err := proposals.CheckRename(from, to); err != nil {
		return err
	}
	return s.each(ctx, now, func(cs *proposals.Changeset) bool { return proposals.ApplyRename(cs, from, to, now) })
}

// MoveFaces implements [proposals.Upkeep.MoveFaces].
func (s *upkeep) MoveFaces(ctx context.Context, id string, moves map[entity.Face]entity.Face, now time.Time) error {
	if err := proposals.CheckMoveFaces(id, moves); err != nil {
		return err
	}
	err := s.each(ctx, now, func(cs *proposals.Changeset) bool {
		return proposals.ApplyMoveFaces(cs, id, moves, now)
	})
	return err
}

// EraseEntity implements [proposals.Upkeep.EraseEntity].
func (s *upkeep) EraseEntity(ctx context.Context, ref entity.Ref, now time.Time) (int, error) {
	if err := proposals.CheckEntityRef(ref); err != nil {
		return 0, err
	}
	n := 0
	err := s.each(ctx, now, proposals.Counted(&n, func(cs *proposals.Changeset) bool {
		return proposals.ApplyErase(cs, ref)
	}))
	return n, err
}

// CountErasable implements [proposals.Upkeep.CountErasable].
func (s *upkeep) CountErasable(ctx context.Context, ref entity.Ref, now time.Time) (int, error) {
	if err := proposals.CheckEntityRef(ref); err != nil {
		return 0, err
	}
	n := 0
	err := s.read(ctx, now, func(live []proposals.Changeset) error {
		for _, cs := range live {
			work := cloneChangeset(cs)
			if proposals.ApplyErase(&work, ref) {
				n++
			}
		}
		return nil
	})
	return n, err
}

// EraseRelation implements [proposals.Upkeep.EraseRelation].
func (s *upkeep) EraseRelation(ctx context.Context, key entity.RelationKey, now time.Time) (int, error) {
	if err := proposals.CheckRelationKey(key); err != nil {
		return 0, err
	}
	n := 0
	err := s.each(ctx, now, proposals.Counted(&n, func(cs *proposals.Changeset) bool {
		return proposals.ApplyEraseRelation(cs, key)
	}))
	return n, err
}

// StoredRefs implements [proposals.Upkeep.StoredRefs]. The document is one value, so
// it is read as a whole.
func (s *upkeep) StoredRefs(ctx context.Context, after entity.Ref, limit int) ([]entity.Ref, error) {
	unlock, err := s.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	d, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	var refs []entity.Ref
	for _, cs := range d.Changesets {
		for _, r := range proposals.IndexRefs(cs) {
			if !r.Own && entity.CompareRefs(r.Ref, after) > 0 {
				refs = append(refs, r.Ref)
			}
		}
	}
	slices.SortFunc(refs, entity.CompareRefs)
	refs = slices.Compact(refs)
	return refs[:min(len(refs), proposals.ClampLimit(limit))], nil
}

// PurgeProposer implements [proposals.Upkeep.PurgeProposer].
func (s *upkeep) PurgeProposer(ctx context.Context, userKey string) (int, error) {
	if err := proposals.CheckUserKey(userKey); err != nil {
		return 0, err
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return 0, err
	}
	defer unlock()
	d, err := s.load(ctx)
	if err != nil {
		return 0, err
	}
	before := len(d.Changesets)
	d.Changesets = slices.DeleteFunc(d.Changesets, func(cs proposals.Changeset) bool {
		return cs.Proposer.UserKey == userKey
	})
	removed := before - len(d.Changesets)
	if removed == 0 {
		return 0, nil
	}
	return removed, s.flush(ctx, d)
}
