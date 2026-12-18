package entitymanager

import (
	"context"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// refuseLiveWrite returns an [*acl.ForbiddenError] when ctx is in proposal
// mode, and records a denied-write row for an attempted write. It runs before
// the paths that skip the ACL: an elevated handle, a cascade and a guarded
// copy. An affordance probe gets the same answer without a row.
func refuseLiveWrite(ctx context.Context, m *Manager, req acl.WriteRequest) error {
	if writemode.From(ctx) == writemode.Live {
		return nil
	}
	decision := acl.Decision{
		RuleKind: writemode.RuleKind,
		RuleID:   writemode.Propose.String(),
		Reason:   writemode.Reason,
	}
	if !isAffordanceProbe(ctx) {
		m.deps.Audit.Record(deniedWriteRecord(ctx, decision, req))
	}
	return &acl.ForbiddenError{Decision: decision}
}
