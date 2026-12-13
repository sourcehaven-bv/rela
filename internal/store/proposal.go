package store

import (
	"context"
	"encoding/json"
	"log/slog"
)

// Proposal names the changeset and the proposer of a write that a reviewer
// accepted (DEC-IVGE7QW). [Attribution] names the reviewer, who made the
// write. A write with no Proposal is a direct one.
//
// It stands next to [Origin] rather than being a kind of it: a copy that an
// accepted change triggers has an origin of its own, and relations have none.
// Like Attribution it is set only at the entitymanager write boundary and
// describes the most recent write to a row, so a direct edit clears it.
type Proposal struct {
	Changeset string `json:"changeset"`
	User      string `json:"user,omitempty"`
	Tool      string `json:"tool,omitempty"`
}

// IsZero reports whether the write was a direct one.
func (p Proposal) IsZero() bool { return p == Proposal{} }

// Column returns the value that a backend stores for p: JSON text, or nil
// (NULL) for a direct write.
func (p Proposal) Column() *string {
	if p.IsZero() {
		return nil
	}
	raw, err := json.Marshal(p)
	if err != nil { // coverage-ignore: a struct of strings always marshals
		return nil
	}
	s := string(raw)
	return &s
}

// ParseProposal reads a stored [Proposal.Column]. A value it cannot read is
// logged and gives the zero Proposal, so it never fails a read of history.
func ParseProposal(column *string) Proposal {
	if column == nil {
		return Proposal{}
	}
	var p Proposal
	if err := json.Unmarshal([]byte(*column), &p); err != nil {
		slog.Warn("store: stored proposal not readable", "error", err)
		return Proposal{}
	}
	return p
}

type proposalKey struct{}

// WithProposal returns a ctx carrying p for the store writes made under it.
func WithProposal(ctx context.Context, p Proposal) context.Context {
	return context.WithValue(ctx, proposalKey{}, p)
}

// ProposalFrom returns the Proposal carried by ctx, or the zero Proposal.
func ProposalFrom(ctx context.Context) Proposal {
	p, _ := ctx.Value(proposalKey{}).(Proposal)
	return p
}
