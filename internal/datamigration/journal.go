package datamigration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/state"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// moveJournalKey is the [state.KV] key of the row moves whose proposals may not
// have followed yet.
const moveJournalKey = "proposals/face-moves.json"

// JournaledMove is one row move that the proposals must follow.
type JournaledMove struct {
	Type string      `json:"type"`
	ID   string      `json:"id"`
	From entity.Face `json:"from"`
	To   entity.Face `json:"to"`
}

// moveJournal records the moves of a batch before its transaction, and drops them
// once the proposals followed. A process that stops in between leaves them, and
// the next migration run or the sweep over the proposals carries them out. Only a
// migration writes it, under the migration lock, so its writes do not race.
type moveJournal struct{ kv state.KV }

func (j moveJournal) read(ctx context.Context) ([]JournaledMove, error) {
	raw, err := j.kv.Get(ctx, moveJournalKey)
	if os.IsNotExist(err) || errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("datamigration: read the move journal: %w", err)
	}
	var moves []JournaledMove
	if err := json.Unmarshal(raw, &moves); err != nil {
		return nil, fmt.Errorf("datamigration: read the move journal: %w", err)
	}
	return moves, nil
}

func (j moveJournal) write(ctx context.Context, moves []JournaledMove) error {
	if len(moves) == 0 {
		if err := j.kv.Delete(ctx, moveJournalKey); err != nil {
			return fmt.Errorf("datamigration: clear the move journal: %w", err)
		}
		return nil
	}
	raw, err := json.Marshal(moves)
	if err != nil {
		return fmt.Errorf("datamigration: write the move journal: %w", err)
	}
	if err := j.kv.Put(ctx, moveJournalKey, raw); err != nil {
		return fmt.Errorf("datamigration: write the move journal: %w", err)
	}
	return nil
}

// add records the moves of batch.
func (j moveJournal) add(ctx context.Context, batch []faceMove) error {
	moves, err := j.read(ctx)
	if err != nil {
		return err
	}
	return j.write(ctx, append(moves, journaled(batch)...))
}

// remove drops the moves of batch.
func (j moveJournal) remove(ctx context.Context, batch []faceMove) error {
	moves, err := j.read(ctx)
	if err != nil {
		return err
	}
	done := journaled(batch)
	return j.write(ctx, slices.DeleteFunc(moves, func(m JournaledMove) bool { return slices.Contains(done, m) }))
}

func journaled(batch []faceMove) []JournaledMove {
	out := make([]JournaledMove, len(batch))
	for i, m := range batch {
		out[i] = JournaledMove{Type: m.e.Type, ID: m.e.ID, From: m.e.Face, To: entity.Face(m.to)}
	}
	return out
}

// settle carries out every journaled move that committed, and then empties the
// journal. A run calls it under the migration lock, so a move whose row is not at
// its new face never committed. On an error the journal stays.
func (j moveJournal) settle(ctx context.Context, st store.Store, refs ProposalRefs) error {
	failed, err := followMoves(ctx, j, st, refs)
	if err != nil {
		return err
	}
	errs := make([]error, len(failed))
	for i, f := range failed {
		errs[i] = f.Err
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return j.write(ctx, nil)
}

// FailedMove is a journaled move whose proposals could not follow.
type FailedMove struct {
	JournaledMove
	Err error
}

// FollowJournaledMoves moves the proposals of each journaled move whose row is at
// its new face and gone from its old one. It writes nothing to the journal. The
// sweep over the proposals calls it before it erases, so that it does not take a
// moved row for a deleted one. It goes on past a move that fails, and returns
// those. The error is for a journal it cannot read: then it followed nothing.
//
// Nil: rejected for every argument.
func FollowJournaledMoves(ctx context.Context, kv state.KV, st store.Store, refs ProposalRefs) ([]FailedMove, error) {
	if kv == nil || st == nil || refs == nil {
		return nil, errors.New("datamigration: FollowJournaledMoves needs a state store, a store and the proposals")
	}
	return followMoves(ctx, moveJournal{kv: kv}, st, refs)
}

func followMoves(ctx context.Context, j moveJournal, st store.Store, refs ProposalRefs) ([]FailedMove, error) {
	moves, err := j.read(ctx)
	if err != nil {
		return nil, err
	}
	var failed []FailedMove
	for _, m := range moves {
		if err := followMove(ctx, st, refs, m); err != nil {
			failed = append(failed, FailedMove{JournaledMove: m, Err: err})
		}
	}
	return failed, nil
}

// followMove moves the proposals of m when its row is at its new face only.
func followMove(ctx context.Context, st store.Store, refs ProposalRefs, m JournaledMove) error {
	done, err := moveCommitted(ctx, st, m)
	if err != nil {
		return fmt.Errorf("datamigration: look at the row of %s: %w", m.ID, err)
	}
	if !done {
		return nil
	}
	if err := refs.FaceMoved(ctx, m.Type, m.ID, m.From, m.To); err != nil {
		return fmt.Errorf("datamigration: the proposals did not follow %s: %w", m.ID, err)
	}
	return nil
}

// moveCommitted reports whether the row of m is at its new face only.
func moveCommitted(ctx context.Context, st store.Store, m JournaledMove) (bool, error) {
	at := func(face entity.Face) (bool, error) {
		_, err := st.GetEntity(ctx, entity.Ref{ID: m.ID, Face: face})
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	}
	there, err := at(m.To)
	if err != nil || !there {
		return false, err
	}
	still, err := at(m.From)
	return !still, err
}
