package proposals

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

const (
	// SweepInterval is the time between two scans of the [Sweeper].
	SweepInterval = 15 * time.Minute
	// SecondLook is how long a row must be gone before the [Sweeper] erases it.
	// It is longer than the hook of a write may take, so a hook that still runs
	// gets to do the work.
	SecondLook = time.Minute
	// LongLook replaces [SecondLook] for an entity store whose rows can leave
	// and come back without a write, such as files that a git branch switch
	// removes and brings back. The sweeper counts it in memory, and
	// [Sweeper.Reset] starts it again. So a process that restarts or regains
	// the lead more often than this erases nothing there; the hooks still do.
	LongLook = 24 * time.Hour
	// recheckChunk is how many rows the last look before an erasure reads at once.
	recheckChunk = 16
)

// SweepStore is the part of a [Store] that the [Sweeper] uses.
type SweepStore interface {
	// Prune removes expired changesets, skipping locked rows until a later pass.
	Prune(ctx context.Context, now time.Time) error
	StoredRefs(ctx context.Context, after entity.Ref, limit int) ([]entity.Ref, error)
	RenameEntity(ctx context.Context, from, to string, now time.Time) error
	EraseEntity(ctx context.Context, ref entity.Ref, now time.Time) (int, error)
}

// StoredRows answers for a batch what the entity store has now. Each method is a
// fixed number of reads.
type StoredRows interface {
	// Missing returns those of refs that are not stored. A ref with the implicit
	// face is the entity, with any face. A soft-deleted row is stored.
	Missing(ctx context.Context, refs []entity.Ref) ([]entity.Ref, error)
	// IDsNow returns, for each of ids that a rename retired, the id that its
	// entity has now. A store that does not record renames returns none.
	IDsNow(ctx context.Context, ids []string) (map[string]string, error)
	// StoredSpellings returns, for each of ids that is stored with any case, the
	// id as it is stored.
	StoredSpellings(ctx context.Context, ids []string) (map[string]string, error)
}

// SweepDeps are the collaborators of a [Sweeper].
type SweepDeps struct {
	Store SweepStore
	Rows  StoredRows
	Clock func() time.Time
	// Erased is told of each row whose ops lost their content, and in how many
	// changesets.
	Erased func(ctx context.Context, ref entity.Ref, changesets int)
	// Wait is how long a row must be gone before its erasure. Zero is
	// [SecondLook].
	Wait time.Duration
	// Held runs at the start of each tick. It returns the rows that this tick
	// must not erase, as they may have moved. After an error the tick does
	// nothing.
	//
	// Nil: accepted; then no row is held.
	Held func(ctx context.Context) ([]entity.Ref, error)
}

// Sweeper finds what the changesets still hold of entities that are gone or
// renamed, and erases or renames it. The hooks do that at once, but one can be
// lost: the process stops, or an append commits just after the hook looked. It is
// not safe for concurrent use.
//
// It never erases on one look. A row that is gone is looked at again after
// [SecondLook], and once more just before its erasure. The entity and the
// changeset are not locked together, so one that comes back within that last
// step is still erased.
type Sweeper struct {
	SweepDeps
	// scanned is when the last complete scan was, zero before the first.
	scanned time.Time
	// suspects are the rows that were gone, and since when.
	suspects map[entity.Ref]time.Time
	// held are the rows that [SweepDeps.Held] gave for this tick.
	held []entity.Ref
}

// SweepReport counts what one [Sweeper.Tick] did.
type SweepReport struct {
	// Renamed is the number of ids whose rename it carried out.
	Renamed int
	// Erased is the number of rows whose ops it erased.
	Erased int
}

// NewSweeper returns a sweeper over d.
//
// Nil: rejected for every field.
func NewSweeper(d SweepDeps) (*Sweeper, error) {
	if d.Store == nil || d.Rows == nil || d.Clock == nil || d.Erased == nil {
		return nil, errors.New("proposals: NewSweeper: store, rows, clock and erased are required")
	}
	if d.Wait == 0 {
		d.Wait = SecondLook
	}
	return &Sweeper{SweepDeps: d, suspects: map[entity.Ref]time.Time{}}, nil
}

// Reset forgets what the sweeper saw, so the next tick scans. Call it when another
// process can have done the work in between.
func (s *Sweeper) Reset() {
	s.scanned = time.Time{}
	clear(s.suspects)
}

// Tick takes the second look at the rows that are due for it, and then scans when
// the last scan is [SweepInterval] ago. Call it every minute. After an error the
// next tick goes on where this one stopped.
func (s *Sweeper) Tick(ctx context.Context) (SweepReport, error) {
	var rep SweepReport
	s.held = nil
	if s.Held != nil {
		held, err := s.Held(ctx)
		if err != nil {
			return rep, fmt.Errorf("proposals: sweep: %w", err)
		}
		s.held = held
	}
	err := s.lookAgain(ctx, &rep)
	if now := s.Clock(); s.scanned.IsZero() || now.Sub(s.scanned) >= SweepInterval {
		pruneErr := s.Store.Prune(ctx, now)
		scanErr := errors.Join(pruneErr, s.scan(ctx, &rep))
		if scanErr == nil {
			s.scanned = now
		}
		err = errors.Join(err, scanErr)
	}
	return rep, err
}

// scan looks at every row that the changesets name.
func (s *Sweeper) scan(ctx context.Context, rep *SweepReport) error {
	var after entity.Ref
	for {
		page, err := s.Store.StoredRefs(ctx, after, MaxPage)
		if err != nil {
			return fmt.Errorf("proposals: sweep: %w", err)
		}
		gone, err := s.resolve(ctx, page, rep)
		if err != nil {
			return err
		}
		s.suspect(gone)
		if len(page) < MaxPage {
			return nil
		}
		after = page[len(page)-1]
	}
}

// suspect notes that refs are gone now, unless it noted that before.
func (s *Sweeper) suspect(refs []entity.Ref) {
	now := s.Clock()
	for _, ref := range refs {
		if _, known := s.suspects[ref]; !known {
			s.suspects[ref] = now
		}
	}
}

// lookAgain erases the suspects that are still gone after [SweepDeps.Wait], and
// drops the others. A row that it only now finds gone, behind a rename, becomes a suspect
// itself.
func (s *Sweeper) lookAgain(ctx context.Context, rep *SweepReport) error {
	now := s.Clock()
	var due []entity.Ref
	for _, ref := range slices.SortedFunc(maps.Keys(s.suspects), entity.CompareRefs) {
		if now.Sub(s.suspects[ref]) >= s.Wait {
			due = append(due, ref)
		}
	}
	var errs []error
	for batch := range slices.Chunk(due, MaxPage) {
		gone, err := s.resolve(ctx, batch, rep)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		for _, ref := range batch {
			if !slices.Contains(gone, ref) {
				delete(s.suspects, ref)
			}
		}
		s.suspect(gone)
		due := slices.DeleteFunc(gone, func(ref entity.Ref) bool { return !slices.Contains(batch, ref) })
		for chunk := range slices.Chunk(due, recheckChunk) {
			if err := s.erase(ctx, chunk, rep); err != nil {
				errs = append(errs, err)
			}
			if ctx.Err() != nil {
				return errors.Join(errs...)
			}
		}
	}
	return errors.Join(errs...)
}

// erase erases those of refs that are still gone at this moment. A failure leaves
// a ref a suspect.
func (s *Sweeper) erase(ctx context.Context, refs []entity.Ref, rep *SweepReport) error {
	gone, err := s.resolve(ctx, refs, rep)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if !slices.Contains(gone, ref) {
			delete(s.suspects, ref)
		}
	}
	s.suspect(gone)
	var errs []error
	for _, ref := range gone {
		if !slices.Contains(refs, ref) || slices.Contains(s.held, ref) {
			continue
		}
		n, err := s.Store.EraseEntity(ctx, ref, s.Clock())
		if err != nil {
			errs = append(errs, fmt.Errorf("proposals: sweep: erase: %w", err))
			continue
		}
		delete(s.suspects, ref)
		if n > 0 {
			rep.Erased++
			s.Erased(ctx, ref, n)
		}
	}
	return errors.Join(errs...)
}

// resolve returns those of refs that are gone. One whose entity only has another
// id now is renamed in the changesets first, and its new id is then tested.
func (s *Sweeper) resolve(ctx context.Context, refs []entity.Ref, rep *SweepReport) ([]entity.Ref, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	missing, err := s.Rows.Missing(ctx, refs)
	if err != nil {
		return nil, fmt.Errorf("proposals: sweep: %w", err)
	}
	if len(missing) == 0 {
		return nil, nil
	}
	missing, moved, err := s.follow(ctx, missing, s.Rows.IDsNow, rep)
	if err != nil {
		return nil, err
	}
	missing, respelled, err := s.follow(ctx, append(missing, moved...), s.Rows.StoredSpellings, rep)
	if err != nil {
		return nil, err
	}
	if len(moved)+len(respelled) == 0 {
		return missing, nil
	}
	missing, err = s.Rows.Missing(ctx, append(missing, respelled...))
	if err != nil {
		return nil, fmt.Errorf("proposals: sweep: %w", err)
	}
	return missing, nil
}

// follow renames in the changesets each id of refs for which idNow gives another
// id. It returns the refs without one, and the new refs of the others.
func (s *Sweeper) follow(
	ctx context.Context, refs []entity.Ref, idNow func(context.Context, []string) (map[string]string, error),
	rep *SweepReport,
) (same, moved []entity.Ref, err error) {
	ids := make([]string, len(refs))
	for i, ref := range refs {
		ids[i] = ref.ID
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	found, err := idNow(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("proposals: sweep: %w", err)
	}
	for _, id := range ids {
		to := found[id]
		if to == "" || to == id {
			continue
		}
		if err := s.Store.RenameEntity(ctx, id, to, s.Clock()); err != nil {
			return nil, nil, fmt.Errorf("proposals: sweep: rename: %w", err)
		}
		rep.Renamed++
	}
	for _, ref := range refs {
		if to := found[ref.ID]; to != "" && to != ref.ID {
			moved = append(moved, entity.Ref{ID: to, Face: ref.Face})
			continue
		}
		same = append(same, ref)
	}
	return same, moved, nil
}
