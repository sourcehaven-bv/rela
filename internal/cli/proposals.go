package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/datamigration"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// proposalEraser erases what the proposals hold of content that is purged.
type proposalEraser interface {
	Count(ctx context.Context, ref entity.Ref) (int, error)
	Purge(ctx context.Context, ref entity.Ref, reason string) (int, error)
	PurgeRelation(ctx context.Context, key entity.RelationKey, reason string) (int, error)
}

// proposalForgetter removes the proposals of one user.
type proposalForgetter interface {
	ForgetUser(ctx context.Context, user, orgID string) (int, error)
}

// proposalKeeper is what the commands need of the proposals.
// appbuild.ProposalKeeper satisfies it.
type proposalKeeper interface {
	datamigration.ProposalRefs
	proposalEraser
	proposalForgetter
}

// ProposalsCmd groups the commands on proposals.
type ProposalsCmd struct {
	ForgetUser ProposalsForgetUserCmd `cmd:"" name:"forget-user" help:"Remove every proposal of one user."`
}

// ProposalsForgetUserCmd removes the proposals that the automated writers of one
// person made, decided ones too (TKT-K5NDTA8).
type ProposalsForgetUserCmd struct {
	User string `arg:"" help:"The user, as the audit log names them."`
	Org  string `help:"Organization id of the user, when they sign in through an organization."`
}

// Run executes `rela proposals forget-user`.
func (c *ProposalsForgetUserCmd) Run(ctx context.Context, svc *writeServices) error {
	if svc.Proposals == nil {
		return errors.New("this project has no store of proposals")
	}
	n, err := svc.Proposals.ForgetUser(ctx, c.User, c.Org)
	if err != nil {
		return err
	}
	if n == 0 {
		out.WriteSuccess("No proposals were stored for %s in organization %q.", c.User, c.Org)
		return nil
	}
	out.WriteSuccess("Removed %d proposal(s) of %s.", n, c.User)
	return nil
}

// reportProposals tells how many proposals hold content of ref, and returns that
// number.
//
// Nil: accepted for p; without proposals there is nothing to tell.
func reportProposals(ctx context.Context, p proposalEraser, ref entity.Ref) (int, error) {
	if p == nil {
		return 0, nil
	}
	n, err := p.Count(ctx, ref)
	if err != nil {
		return 0, fmt.Errorf("count the proposals on %s: %w", ref, err)
	}
	if n > 0 {
		out.WriteInfo("%d proposal(s) hold content of %s. A --commit erases it there too.", n, ref)
	}
	return n, nil
}

// purgeProposals erases what the proposals hold of ref. A failure is an error, so
// the operator runs the command again: it then erases them even when no version
// is left.
//
// Nil: accepted for p.
func purgeProposals(ctx context.Context, p proposalEraser, ref entity.Ref, reason string) error {
	if p == nil {
		return nil
	}
	n, err := p.Purge(ctx, ref, reason)
	return reportPurgedProposals(n, err, ref.String())
}

// purgeRelationProposals is [purgeProposals] for a relation.
//
// Nil: accepted for p.
func purgeRelationProposals(ctx context.Context, p proposalEraser, key entity.RelationKey, reason string) error {
	if p == nil {
		return nil
	}
	n, err := p.PurgeRelation(ctx, key, reason)
	return reportPurgedProposals(n, err, key.String())
}

func reportPurgedProposals(n int, err error, target string) error {
	if err != nil {
		return fmt.Errorf("the proposals on %s still hold its content; run the purge again: %w", target, err)
	}
	if n > 0 {
		out.WriteSuccess("Erased the content of %s in %d proposal(s).", target, n)
	}
	return nil
}

// noteRelationProposals tells that a purge of a relation reaches the proposals.
//
// Nil: accepted for p; without proposals there is nothing to tell.
func noteRelationProposals(p proposalEraser) {
	if p != nil {
		out.WriteInfo("A --commit also erases the content of proposals on this relation.")
	}
}
