package appbuild

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// eraseCause says in the audit log why proposals lost their content.
type eraseCause string

const (
	causeDelete     eraseCause = "delete"
	causePurge      eraseCause = "purge"
	causeSweep      eraseCause = "sweep"
	causeForgetUser eraseCause = "forget-user"
)

// ProposalKeeper keeps the proposals in step with the graph: it follows
// renames, moves and deletes, and erases on request. Each erasure that changed a
// proposal leaves one [audit.OpEraseProposals] record.
//
// It rides the [entitymanager.AliasRewriter] hook for the reason
// buildRefHolders gives. [proposals.Sweeper] repairs what a lost hook leaves.
type ProposalKeeper struct {
	store proposals.Upkeep
	audit audit.Audit
	now   func() time.Time
}

var (
	_ entitymanager.AliasRewriter = (*ProposalKeeper)(nil)
	_ entitymanager.FaceMover     = (*ProposalKeeper)(nil)
)

// ProposalUpkeep returns the keeper of the proposals of s.
//
// Nil: returned without [WithProposals]; there are no proposals then.
func ProposalUpkeep(s *Services) *ProposalKeeper {
	if s.base == nil {
		return nil
	}
	return newProposalKeeper(s.base)
}

// newProposalKeeper returns the keeper over the proposal store of base.
//
// Nil: returned when base has no such store; newAliasFanout drops it.
func newProposalKeeper(base *SharedBase) *ProposalKeeper {
	st := base.opts.seams.proposals.store
	if st == nil {
		return nil
	}
	return &ProposalKeeper{store: st, audit: base.cfg.Audit, now: base.clock()}
}

// EntityRenamed moves the proposals on oldID to newID.
func (k *ProposalKeeper) EntityRenamed(ctx context.Context, oldID, newID string) error {
	if err := k.store.RenameEntity(ctx, oldID, newID, k.now()); err != nil {
		return fmt.Errorf("proposals: follow a rename: %w", err)
	}
	return nil
}

// EntityDeleted erases what the proposals hold of entity id. A soft delete does not
// get here until its purge.
func (k *ProposalKeeper) EntityDeleted(ctx context.Context, id string) error {
	_, err := k.erase(ctx, entity.Ref{ID: id, Face: entity.ImplicitFace}, causeDelete)
	return err
}

// EntityFaceDeleted erases what the proposals hold of one content state. The
// implicit face would mean the whole entity here, and that is still there.
func (k *ProposalKeeper) EntityFaceDeleted(ctx context.Context, id string, face entity.Face) error {
	if face.IsImplicit() {
		return nil
	}
	_, err := k.erase(ctx, entity.Ref{ID: id, Face: face}, causeDelete)
	return err
}

// FaceMoved moves the proposals on one content state to another.
func (k *ProposalKeeper) FaceMoved(ctx context.Context, _, id string, from, to entity.Face) error {
	if from == to {
		return nil
	}
	if err := k.store.MoveFace(ctx, id, from, to, k.now()); err != nil {
		return fmt.Errorf("proposals: follow a move: %w", err)
	}
	return nil
}

// Count returns how many proposals [ProposalKeeper.Purge] would change.
func (k *ProposalKeeper) Count(ctx context.Context, ref entity.Ref) (int, error) {
	return k.store.CountErasable(ctx, ref, k.now())
}

// Purge erases what the proposals hold of ref, which can still exist, and returns
// how many changed.
func (k *ProposalKeeper) Purge(ctx context.Context, ref entity.Ref) (int, error) {
	return k.erase(ctx, ref, causePurge)
}

// PurgeRelation erases what the proposals hold of the relation key and returns how
// many changed.
func (k *ProposalKeeper) PurgeRelation(ctx context.Context, key entity.RelationKey) (int, error) {
	n, err := k.store.EraseRelation(ctx, key, k.now())
	if err != nil {
		return 0, fmt.Errorf("proposals: erase a relation: %w", err)
	}
	k.record(ctx, &audit.Subject{
		Kind: "relation", RelationType: key.Type, FromID: key.From, FromFace: string(key.FromFace), ToID: key.To,
	}, n, causePurge)
	return n, nil
}

// ForgetUser removes every proposal of user in the organization orgID, for an
// erasure request about that person, and returns how many. orgID is empty for a user
// without one. The audit record does not name the user.
func (k *ProposalKeeper) ForgetUser(ctx context.Context, user, orgID string) (int, error) {
	key, err := proposer.UserKey(user, orgID)
	if err != nil {
		return 0, fmt.Errorf("proposals: forget a user: %w", err)
	}
	n, err := k.store.PurgeProposer(ctx, key)
	if err != nil {
		return 0, fmt.Errorf("proposals: forget a user: %w", err)
	}
	k.record(ctx, nil, n, causeForgetUser)
	return n, nil
}

func (k *ProposalKeeper) erase(ctx context.Context, ref entity.Ref, cause eraseCause) (int, error) {
	n, err := k.store.EraseEntity(ctx, ref, k.now())
	if err != nil {
		return 0, fmt.Errorf("proposals: erase an entity: %w", err)
	}
	k.record(ctx, entitySubject(ref), n, cause)
	return n, nil
}

func entitySubject(ref entity.Ref) *audit.Subject {
	return &audit.Subject{Kind: "entity", ID: ref.ID, Face: string(ref.Face)}
}

// record audits an erasure in n changesets, and nothing when n is 0.
//
// Nil: accepted for subject; a forgotten user is not named.
func (k *ProposalKeeper) record(ctx context.Context, subject *audit.Subject, n int, cause eraseCause) {
	if n == 0 || k.audit == nil {
		return
	}
	k.audit.Record(audit.Record{
		Time:        k.now().UTC(),
		Op:          audit.OpEraseProposals,
		Subject:     subject,
		Principal:   principal.From(ctx),
		AssertedBy:  audit.AssertedByFrom(ctx),
		TriggeredBy: audit.TriggeredByFrom(ctx),
		Summary:     fmt.Sprintf("changesets=%d cause=%s", n, cause),
	})
}

// newProposalSweeper returns the sweep over the proposals of base and the entities of
// st.
//
// Nil: returned without an error when base has no proposal store; there is nothing
// to sweep then.
//
//nolint:nilnil // nil without an error is the documented answer without a proposal store
func newProposalSweeper(base *SharedBase, st store.Store) (*proposals.Sweeper, error) {
	k := newProposalKeeper(base)
	if k == nil {
		return nil, nil
	}
	rows, err := newStoredRows(st)
	if err != nil {
		return nil, err
	}
	return proposals.NewSweeper(proposals.SweepDeps{
		Store: k.store, Rows: rows, Clock: k.now,
		Erased: func(ctx context.Context, ref entity.Ref, n int) {
			k.record(ctx, entitySubject(ref), n, causeSweep)
		},
	})
}

// storedRows is the [proposals.StoredRows] over the raw store. It reads with no
// ACL: the sweep acts for the system and shows nothing it reads.
type storedRows struct{ st store.Store }

var _ proposals.StoredRows = storedRows{}

func newStoredRows(st store.Store) (storedRows, error) {
	if st == nil {
		return storedRows{}, errors.New("proposals: the sweep needs an entity store")
	}
	return storedRows{st: st}, nil
}

// Missing implements [proposals.StoredRows]. It reads the live rows, then the
// soft-deleted ones, and then the live rows once more for one that was restored
// between the first two reads. It stops when none is missing.
func (r storedRows) Missing(ctx context.Context, refs []entity.Ref) ([]entity.Ref, error) {
	exist := anchorExistence(r)
	for _, read := range []facesRead{exist.live, exist.marked, exist.live} {
		if len(refs) == 0 {
			return nil, nil
		}
		ids := make([]string, len(refs))
		for i, ref := range refs {
			ids[i] = ref.ID
		}
		found, err := read(ctx, ids)
		if err != nil {
			return nil, err
		}
		refs = without(refs, found)
	}
	return refs, nil
}

// without returns those of refs that found does not have. The implicit face is
// found with any face.
func without(refs []entity.Ref, found map[string][]entity.Face) []entity.Ref {
	return slices.DeleteFunc(slices.Clone(refs), func(ref entity.Ref) bool {
		faces, ok := found[ref.ID]
		return ok && (ref.Face.IsImplicit() || slices.Contains(faces, ref.Face))
	})
}

// facesRead returns the faces that one kind of row has for ids.
type facesRead func(ctx context.Context, ids []string) (map[string][]entity.Face, error)

// IDsNow implements [proposals.StoredRows] with none on a store that does not
// record renames.
func (r storedRows) IDsNow(ctx context.Context, ids []string) (map[string]string, error) {
	retired, ok := r.st.(store.RetiredIDs)
	if !ok {
		return map[string]string{}, nil
	}
	return retired.Successors(ctx, ids)
}

// StoredSpellings implements [proposals.StoredRows].
func (r storedRows) StoredSpellings(ctx context.Context, ids []string) (map[string]string, error) {
	return r.st.StoredSpellings(ctx, ids)
}
