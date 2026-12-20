package audit

import "context"

// Proposal names the changeset a reviewer accepted, for the writes made on
// that decision (DEC-IVGE7QW). The record's Principal is the reviewer.
// It describes a write and grants nothing.
type Proposal struct {
	Changeset string `json:"changeset"`
	// Identity is the proposer as the ACL resolved it; User and Tool are the
	// proposer's principal.
	Identity string `json:"identity,omitempty"`
	User     string `json:"user,omitempty"`
	Tool     string `json:"tool,omitempty"`
	// EditedBy is the reviewer who changed the proposed value before it was
	// accepted; empty when nobody did.
	EditedBy string `json:"edited_by,omitempty"`
	// ResolvedBy names the reviewers whose choices about conflicts the write
	// follows; empty when there were none.
	ResolvedBy string `json:"resolved_by,omitempty"`
}

// IsZero reports whether p names no proposal.
func (p Proposal) IsZero() bool { return p == Proposal{} }

func (p Proposal) cleaned() Proposal {
	return Proposal{
		Changeset: clean(p.Changeset), Identity: clean(p.Identity),
		User: clean(p.User), Tool: clean(p.Tool), EditedBy: clean(p.EditedBy),
		ResolvedBy: clean(p.ResolvedBy),
	}
}

// proposalKey is the context key of the current [Proposal].
type proposalKey struct{}

// WithProposal returns a derived context whose writes name p, with control
// characters removed and long values cut. The zero Proposal clears it. Only
// code that applies an accepted changeset, or runs work such a write queued,
// may call it.
func WithProposal(ctx context.Context, p Proposal) context.Context {
	return context.WithValue(ctx, proposalKey{}, p.cleaned())
}

// ProposalFrom returns the [Proposal] carried by ctx, or the zero Proposal.
func ProposalFrom(ctx context.Context) Proposal {
	p, _ := ctx.Value(proposalKey{}).(Proposal)
	return p
}
