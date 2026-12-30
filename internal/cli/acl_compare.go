package cli

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/aclmap"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/output"
)

type policyComparison struct {
	Current   *aclmap.CanResult `json:"current"`
	Candidate *aclmap.CanResult `json:"candidate"`
	Change    string            `json:"change"`
}

func (c *ACLCanCmd) printDecision(ctx context.Context, svc *readServices, current *aclmap.CanResult) error {
	enc := json.NewEncoder(out.Out)
	enc.SetIndent("", "  ")
	if c.Compare == "" {
		if out.Format == output.FormatJSON {
			return enc.Encode(current)
		}
		writeCanText(current)
		return nil
	}
	candidate, err := c.candidateDecision(ctx, svc)
	if err != nil {
		return fmt.Errorf("compare policy %q: %w", c.Compare, err)
	}
	change := "unchanged"
	switch {
	case current.Allowed && !candidate.Allowed:
		change = "lost"
	case !current.Allowed && candidate.Allowed:
		change = "gained"
	}
	if out.Format == output.FormatJSON {
		return enc.Encode(policyComparison{Current: current, Candidate: candidate, Change: change})
	}
	out.WriteMessage("Current policy")
	writeCanText(current)
	out.WriteMessage("Candidate policy")
	writeCanText(candidate)
	out.WriteMessage("Access %s", change)
	return nil
}

func (c *ACLCanCmd) candidateDecision(ctx context.Context, svc *readServices) (*aclmap.CanResult, error) {
	data, err := svc.Config.Load(ctx, c.Compare)
	if err != nil {
		return nil, err
	}
	policy, err := acl.ParsePolicy(data, c.Compare)
	if err != nil {
		return nil, err
	}
	if validationErr := appbuild.CheckACLPolicy(policy, svc.Meta, svc.Store); validationErr != nil {
		return nil, validationErr
	}
	engine, err := newACLEngine(svc, policy)
	if err != nil {
		return nil, err
	}
	return engine.Can(ctx, c.Principal, acl.Verb(c.Verb), c.Entity)
}
