// Package kvproposals is the [proposals.Store] backend for the single-process
// tiers (fs, memory, sqlite, desktop), keeping every changeset in one
// [state.KV] document.
//
// Every method takes the store's mutex and then its [Locker], re-reads the
// document, applies one of the proposals.Apply functions and writes the
// document back, so each method is atomic and the caps hold. The Locker
// excludes other processes over the same cache directory; several machines
// are out of scope, and the postgres build uses pgproposals for that.
package kvproposals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/state"
)

// StateKey is where the document lives inside the KV.
const StateKey = "proposals.json"

// Locker excludes every other writer of the document for the span of one
// read-modify-write, other processes over the same KV included.
type Locker interface {
	Lock(ctx context.Context) (unlock func(), err error)
}

// Store is a [proposals.Store] over a [state.KV].
type Store struct {
	kv     state.KV
	locker Locker
	mu     sync.Mutex
}

var _ proposals.Store = (*Store)(nil)

type document struct {
	Changesets []proposals.Changeset `json:"changesets"`
}

// New constructs a Store.
//
// Nil: rejected for both arguments, so a wiring mistake fails at
// construction rather than at the first proposal.
func New(kv state.KV, locker Locker) (*Store, error) {
	if kv == nil {
		return nil, errors.New("kvproposals: state KV must be non-nil")
	}
	if locker == nil {
		return nil, errors.New("kvproposals: locker must be non-nil")
	}
	return &Store{kv: kv, locker: locker}, nil
}

// Close implements [proposals.Store.Close]; the KV belongs to the caller.
func (s *Store) Close() error { return nil }

func (s *Store) lock(ctx context.Context) (func(), error) {
	s.mu.Lock()
	unlock, err := s.locker.Lock(ctx)
	if err != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("kvproposals: lock %s: %w", StateKey, err)
	}
	// nosemgrep: trailofbits.go.missing-unlock-before-return.missing-unlock-before-return
	return func() {
		unlock()
		s.mu.Unlock()
	}, nil
}

// load reads the document. A corrupt document is an error, not an empty
// one: changesets are work people have not reviewed yet.
func (s *Store) load(ctx context.Context) (*document, error) {
	data, err := s.kv.Get(ctx, StateKey)
	if os.IsNotExist(err) {
		return &document{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("kvproposals: read %s: %w", StateKey, err)
	}
	var d document
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("kvproposals: %s is not valid JSON (move it aside to start over): %w", StateKey, err)
	}
	return &d, nil
}

func (s *Store) flush(ctx context.Context, d *document) error {
	data, err := proposals.Encode(d)
	if err != nil {
		return fmt.Errorf("kvproposals: encode %s: %w", StateKey, err)
	}
	if err := s.kv.Put(ctx, StateKey, data); err != nil {
		return fmt.Errorf("kvproposals: write %s: %w", StateKey, err)
	}
	return nil
}

// read runs fn over the live changesets under the lock.
func (s *Store) read(ctx context.Context, now time.Time, fn func(live []proposals.Changeset) error) error {
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	d, err := s.load(ctx)
	if err != nil {
		return err
	}
	return fn(liveOnly(d.Changesets, now))
}

// write runs fn over the document with expired changesets pruned, and writes
// it back when fn succeeds.
func (s *Store) write(ctx context.Context, now time.Time, fn func(d *document) error) error {
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	d, err := s.load(ctx)
	if err != nil {
		return err
	}
	d.Changesets = liveOnly(d.Changesets, now)
	if err := fn(d); err != nil {
		return err
	}
	return s.flush(ctx, d)
}

func liveOnly(all []proposals.Changeset, now time.Time) []proposals.Changeset {
	return slices.DeleteFunc(slices.Clone(all), func(cs proposals.Changeset) bool { return !cs.Live(now) })
}

// mutate applies fn to the live changeset id and writes the result back.
func (s *Store) mutate(
	ctx context.Context, id string, now time.Time, fn func(cs *proposals.Changeset) error,
) (proposals.Changeset, error) {
	var out proposals.Changeset
	err := s.write(ctx, now, func(d *document) error {
		i := slices.IndexFunc(d.Changesets, func(cs proposals.Changeset) bool { return cs.ID == id })
		if i < 0 {
			return proposals.ErrNotFound
		}
		cs := cloneChangeset(d.Changesets[i])
		if err := fn(&cs); err != nil {
			return err
		}
		d.Changesets[i] = cs
		out = cs
		return nil
	})
	return out, err
}

// each applies fn to every live changeset and writes back those it changed.
func (s *Store) each(ctx context.Context, now time.Time, fn func(cs *proposals.Changeset) bool) error {
	return s.write(ctx, now, func(d *document) error {
		for i := range d.Changesets {
			cs := cloneChangeset(d.Changesets[i])
			if fn(&cs) {
				d.Changesets[i] = cs
			}
		}
		return nil
	})
}

func cloneChangeset(cs proposals.Changeset) proposals.Changeset {
	cs.Ops = slices.Clone(cs.Ops)
	return cs
}

// Create implements [proposals.Store.Create].
func (s *Store) Create(ctx context.Context, cs proposals.Changeset, now time.Time) (proposals.Changeset, error) {
	if err := proposals.CheckChangeset(cs, now); err != nil {
		return proposals.Changeset{}, err
	}
	now = proposals.Instant(now)
	cs.Status = proposals.StatusOpen
	cs.Created, cs.Updated, cs.Expires = now, now, proposals.Instant(cs.Expires)
	cs.Ops, cs.Revision = []proposals.Op{}, 1
	err := s.write(ctx, now, func(d *document) error {
		if slices.ContainsFunc(d.Changesets, func(have proposals.Changeset) bool { return have.ID == cs.ID }) {
			return proposals.ErrConflict
		}
		if err := proposals.CountUsage(d.Changesets, cs.Proposer, cs.Source).Check(); err != nil {
			return err
		}
		d.Changesets = append(d.Changesets, cs)
		return nil
	})
	if err != nil {
		return proposals.Changeset{}, err
	}
	return cs, nil
}

// Usage implements [proposals.Store.Usage].
func (s *Store) Usage(
	ctx context.Context, p proposals.Proposer, source string, now time.Time,
) (proposals.Usage, error) {
	var out proposals.Usage
	err := s.read(ctx, now, func(live []proposals.Changeset) error {
		out = proposals.CountUsage(live, p, source)
		return nil
	})
	return out, err
}

// Append implements [proposals.Store.Append].
func (s *Store) Append(
	ctx context.Context, id string, p proposals.Proposer, source string, revision int64, ops []proposals.Op,
	now time.Time,
) (proposals.Changeset, error) {
	if err := proposals.CheckOps(ops); err != nil {
		return proposals.Changeset{}, err
	}
	var out proposals.Changeset
	err := s.write(ctx, now, func(d *document) error {
		i := slices.IndexFunc(d.Changesets, func(cs proposals.Changeset) bool { return cs.ID == id })
		if i < 0 {
			return proposals.ErrNotFound
		}
		cs := cloneChangeset(d.Changesets[i])
		if err := proposals.ApplyAppend(&cs, p, source, revision, ops, now); err != nil {
			return err
		}
		if err := proposals.CheckAppendIDs(ops, reserved(d.Changesets)); err != nil {
			return err
		}
		d.Changesets[i], out = cs, cs
		return nil
	})
	return out, err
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
	return s.write(ctx, now, func(d *document) error {
		i := slices.IndexFunc(d.Changesets, func(cs proposals.Changeset) bool { return cs.ID == id })
		if i < 0 {
			return proposals.ErrNotFound
		}
		if err := proposals.CheckDiscard(d.Changesets[i], p, source); err != nil {
			return err
		}
		d.Changesets = slices.Delete(d.Changesets, i, i+1)
		return nil
	})
}

func reserved(live []proposals.Changeset) []string {
	ids := make([]string, 0, len(live))
	for _, cs := range live {
		ids = append(ids, proposals.ReservedIDs(cs)...)
	}
	return ids
}

// HighestReserved implements [proposals.Store.HighestReserved].
func (s *Store) HighestReserved(ctx context.Context, prefix string, now time.Time) (int, error) {
	top := 0
	err := s.read(ctx, now, func(live []proposals.Changeset) error {
		for _, id := range reserved(live) {
			if n, ok := entity.SequentialNumber(id, prefix); ok && n <= proposals.MaxReservedNumber {
				top = max(top, n)
			}
		}
		return nil
	})
	return top, err
}

// Get implements [proposals.Store.Get].
func (s *Store) Get(ctx context.Context, id string, now time.Time) (proposals.Changeset, error) {
	var out proposals.Changeset
	err := s.read(ctx, now, func(live []proposals.Changeset) error {
		i := slices.IndexFunc(live, func(cs proposals.Changeset) bool { return cs.ID == id })
		if i < 0 {
			return proposals.ErrNotFound
		}
		out = live[i]
		return nil
	})
	return out, err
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
	var all []proposals.Summary
	err = s.read(ctx, now, func(live []proposals.Changeset) error {
		for _, cs := range live {
			if f.Matches(cs) && (!hasAfter || after.After(cs.Created, cs.ID)) {
				all = append(all, cs.Summarize(now))
			}
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	proposals.SortSummaries(all)
	if len(all) <= limit {
		return all, "", nil
	}
	last := all[limit-1]
	return all[:limit], proposals.Cursor{Created: last.Created, ID: last.ID}.Encode(), nil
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
	return s.each(ctx, now, func(cs *proposals.Changeset) bool { return proposals.ApplyRename(cs, from, to, now) })
}

// MarkStale implements [proposals.Store.MarkStale].
func (s *Store) MarkStale(ctx context.Context, id string, now time.Time) error {
	if err := proposals.CheckEntityID(id); err != nil {
		return err
	}
	return s.each(ctx, now, func(cs *proposals.Changeset) bool { return proposals.ApplyMarkStale(cs, id, now) })
}

// PurgeEntity implements [proposals.Store.PurgeEntity].
func (s *Store) PurgeEntity(ctx context.Context, id string, now time.Time) error {
	if err := proposals.CheckEntityID(id); err != nil {
		return err
	}
	return s.each(ctx, now, func(cs *proposals.Changeset) bool { return proposals.ApplyPurge(cs, id, now) })
}

// PurgeProposer implements [proposals.Store.PurgeProposer].
func (s *Store) PurgeProposer(ctx context.Context, userKey string) error {
	if err := proposals.CheckUserKey(userKey); err != nil {
		return err
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	d, err := s.load(ctx)
	if err != nil {
		return err
	}
	d.Changesets = slices.DeleteFunc(d.Changesets, func(cs proposals.Changeset) bool {
		return cs.Proposer.UserKey == userKey
	})
	return s.flush(ctx, d)
}
