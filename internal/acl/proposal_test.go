package acl_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

type otherACL struct{}

func (otherACL) AuthorizeWrite(context.Context, acl.WriteRequest) acl.Decision {
	return acl.Decision{Allow: true}
}

func TestDecideProposal(t *testing.T) {
	policy, err := acl.LoadPolicyBytes([]byte(`
roles:
  editor: {read: ["*"], update: ["ticket"]}
assignments:
  alice: editor
`))
	require.NoError(t, err)
	d, err := acl.NewDeclarative(policy, acl.NullGraph{}, acl.NullGraphQueryer{})
	require.NoError(t, err)
	ctx := writemode.With(principal.With(context.Background(),
		principal.Principal{User: "alice", Tool: principal.ToolMCP}), writemode.Propose)
	bound := acltest.Bind(ctx, t, d)
	update := acl.WriteRequest{Op: acl.OpUpdate, Subject: acl.NewEntitySubject("ticket", "T-1", "")}
	del := acl.WriteRequest{Op: acl.OpDelete, Subject: acl.NewEntitySubject("ticket", "T-1", "")}

	tests := []struct {
		name string
		ctx  context.Context //nolint:containedctx // table case: the bound identity is the input
		a    acl.ACL
		req  acl.WriteRequest
		want bool
	}{
		{"granted", bound, d, update, true},
		{"not granted", bound, d, del, false},
		{"no bound identity", ctx, d, update, false},
		{"no policy", ctx, acl.NopACL{}, del, true},
		{"read only", ctx, acl.ReadOnlyACL{}, update, false},
		{"unknown implementation", ctx, otherACL{}, update, false},
		{"nil", ctx, nil, update, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := acl.DecideProposal(tc.ctx, tc.a, tc.req)
			assert.Equal(t, tc.want, got.Allow)
			if !tc.want {
				assert.NotEmpty(t, got.RuleKind)
			}
		})
	}
	assert.False(t, d.AuthorizeWrite(bound, update).Allow, "the live write stays refused")
}
