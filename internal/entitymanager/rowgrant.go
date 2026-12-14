package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// withRowGrantCheck puts the part of req's authorization another writer can
// change between the check and the write in front of txCheck: whether the
// stored row meets the `when:` of the caller's grants (TKT-3X3P163). Inside
// the write's transaction it asks the whole question again.
//
// settle takes the transaction's error. After a refusal here it writes the
// `denied-write` record and returns the refusal, and any other error is
// returned as it is.
func withRowGrantCheck(
	ctx context.Context, m *Manager, entityType string, req acl.WriteRequest, txCheck func(context.Context) error,
) (check func(context.Context) error, settle func(error) error) {
	if m.bypassACL || m.cascadeWrite || !acl.WriteDependsOnRow(m.deps.ACL, entityType) {
		return txCheck, func(err error) error { return err }
	}
	var refused error
	judge := func(txCtx context.Context) error {
		refused = nil
		if d := m.deps.ACL.AuthorizeWrite(acl.WithoutLocalRolePrime(txCtx), req); !d.Allow {
			refused = &acl.ForbiddenError{Decision: d}
		}
		return refused
	}
	return chainTxChecks(judge, txCheck), func(err error) error {
		if refused == nil {
			return err
		}
		recordDenied(ctx, m, refused, req)
		return refused
	}
}

// recordDenied writes the `denied-write` record of refused, a refusal of req.
func recordDenied(ctx context.Context, m *Manager, refused error, req acl.WriteRequest) {
	if forbidden, ok := errors.AsType[*acl.ForbiddenError](refused); ok {
		m.deps.Audit.Record(deniedWriteRecord(ctx, forbidden.Decision, req))
	}
}

// forgetRowDependent drops the subjects whose verdict depends on the stored
// row's values ([acl.WriteDependsOnRow]), so that the next check asks them
// again. A family operation calls it once, at the start of its transaction
// and before its first write: after a rename the old id has no row to judge.
func (a familyAuthorization) forgetRowDependent(gate acl.ACL) {
	maps.DeleteFunc(a, func(f familyFace, _ bool) bool { return acl.WriteDependsOnRow(gate, f.typ) })
}

// cascadeSources is what a cascade delete knows about the sources of the
// relations it destroys, read once for all of them.
//
// It reads through the transaction's view, not the outer store: the
// authorized set and the deleted set must come from one serialization, and on
// pgstore the outer handle is a pool that would lend a second connection.
type cascadeSources struct {
	m *Manager
	// families holds the stored sources. A missing one is the zero family,
	// whose empty type no role grants, so its edges are refused.
	families map[string]entityFamily
	// rowDependent marks the sources whose own values decide the verdict
	// ([acl.WriteDependsOnRow]).
	rowDependent map[string]bool
	// primed is a context that holds the answers about those sources, read in
	// one batch inside the transaction.
	primed context.Context //nolint:containedctx // lives for one cascade check, inside its transaction
}

func readCascadeSources(
	ctx context.Context, m *Manager, tx store.Store, relations ...[]*entity.Relation,
) (*cascadeSources, error) {
	var ids []string
	for _, rel := range slices.Concat(relations...) {
		if rel != nil {
			ids = append(ids, rel.From)
		}
	}
	slices.Sort(ids)
	families, err := lookupFamilies(ctx, tx, slices.Compact(ids))
	if err != nil {
		return nil, fmt.Errorf("resolve the sources of the relations: %w", err)
	}
	s := &cascadeSources{m: m, families: families, rowDependent: map[string]bool{}}
	if m.bypassACL || m.cascadeWrite {
		return s, nil
	}
	var dependent []string
	for id, fam := range families {
		if acl.WriteDependsOnRow(m.deps.ACL, fam.typ) {
			s.rowDependent[id] = true
			dependent = append(dependent, id)
		}
	}
	s.primed = acl.PrimeLocalRoles(withAffordanceProbe(acl.WithoutLocalRolePrime(ctx)), dependent)
	return s, nil
}

// authorize answers whether the caller may delete an edge from the source id.
// It records nothing: the caller records one refusal per kind of edge, not
// one per source.
func (s *cascadeSources) authorize(id string, sub acl.RelationSubject) error {
	sub.FromID = id
	req := acl.WriteRequest{Op: acl.OpDelete, Subject: sub}
	if err := refuseManagedWrite(s.primed, s.m, req); err != nil {
		return err
	}
	if d := s.m.deps.ACL.AuthorizeWrite(s.primed, req); !d.Allow {
		return &acl.ForbiddenError{Decision: d}
	}
	return nil
}
