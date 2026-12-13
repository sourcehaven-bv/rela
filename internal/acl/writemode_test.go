package acl_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

const writeModePolicy = `
roles:
  editor: {read: ["*"], create: ["*"], update: ["*"], delete: ["*"]}
assignments: {alice: editor}
client_baselines:
  agents: {applies_to: [agent], writes: propose}
  apps: {applies_to: [app], writes: live, deny_delete: [ticket]}
scope_grants:
  "tickets:write": {create: [ticket], update: [ticket], delete: [ticket]}
`

func clientRequest(t *testing.T, kind string, scopes ...string) (*acl.Declarative, context.Context) {
	t.Helper()
	policy, err := acl.LoadPolicyBytes([]byte(writeModePolicy))
	require.NoError(t, err)
	d, err := acl.NewDeclarative(policy, acl.NullGraph{}, acl.NullGraphQueryer{})
	require.NoError(t, err)
	p := principal.VerifiedFrom("alice", principal.ToolDataEntry,
		principal.Claims{PrincipalType: kind, Scopes: scopes})
	ctx, err := acl.BindRequest(principal.With(context.Background(), p), d)
	require.NoError(t, err)
	return d, ctx
}

func TestWriteMode_ClientBaseline(t *testing.T) {
	update := acl.WriteRequest{Op: acl.OpUpdate, Subject: acl.NewEntitySubject("ticket", "TKT-1", "")}
	tests := []struct {
		name   string
		kind   string
		scopes []string
		want   writemode.Mode
	}{
		{"user is live", "user", nil, writemode.Live},
		{"app is live", "app", nil, writemode.Live},
		{"agent proposes", "agent", nil, writemode.Propose},
		{"a scope cannot return an agent to live", "agent", []string{"tickets:write"}, writemode.Propose},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d, ctx := clientRequest(t, tc.kind, tc.scopes...)
			assert.Equal(t, tc.want, writemode.From(ctx))

			r, err := d.RequestFrom(ctx)
			require.NoError(t, err)
			assert.Equal(t, tc.want, acl.WriteModeOf(r))
			assert.Equal(t, tc.want, acl.WriteModeOf(acl.RetoolRequest(r, principal.ToolMCP)))

			live := tc.want == writemode.Live
			assert.Equal(t, live, d.AuthorizeWrite(ctx, update).Allow)
			assert.Equal(t, live, acl.AuthorizePreRoleWrite(ctx, d, update).Allow)
			unmarked := r.AuthorizeWrite(context.Background(), update)
			assert.Equal(t, live, unmarked.Allow, "the request knows its mode without the ctx")
			if !live {
				assert.Equal(t, writemode.RuleKind, unmarked.RuleKind)
			}

			assert.True(t, acl.AuthorizeProposal(ctx, r, update).Allow)
			del := acl.WriteRequest{Op: acl.OpDelete, Subject: acl.NewEntitySubject("ticket", "TKT-1", "")}
			assert.Equal(t, tc.kind != "app", acl.AuthorizeProposal(ctx, r, del).Allow,
				"a proposal still meets the client ceiling")
			readable, err := r.PermitsRead(ctx, "ticket", "TKT-1")
			require.NoError(t, err)
			assert.True(t, readable, "the mode limits writes, not reads")
		})
	}
}

func TestWriteMode_NopACL(t *testing.T) {
	req := acl.WriteRequest{Op: acl.OpCreate, Subject: acl.NewEntitySubject("ticket", "", "")}
	ctx := context.Background()
	assert.True(t, acl.NopACL{}.AuthorizeWrite(ctx, req).Allow)
	denied := acl.NopACL{}.AuthorizeWrite(writemode.With(ctx, writemode.Propose), req)
	assert.False(t, denied.Allow)
	assert.Equal(t, writemode.RuleKind, denied.RuleKind)
}

func TestWriteMode_PolicyErrors(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{"bad value", "client_baselines:\n  a: {applies_to: [agent], writes: proposal}\n", "unknown write mode"},
		{"misspelled key", "client_baselines:\n  a: {applies_to: [agent], write: propose}\n", `unknown key "write"`},
		{"on a scope grant", "scope_grants:\n  s: {writes: live, create: [ticket]}\n", `unknown key "writes"`},
		{"misspelled deny", "client_baselines:\n  a: {applies_to: [app], deny_writes: [ticket]}\n", "unknown key"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := acl.LoadPolicyBytes([]byte(tc.body))
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// TestRestrictionKeys_MatchTheStruct fails when an axis is added to
// Restriction without its key, which would make every policy using it fail
// to load.
func TestRestrictionKeys_MatchTheStruct(t *testing.T) {
	for field := range reflect.TypeFor[acl.Restriction]().Fields() {
		key, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		_, err := acl.LoadPolicyBytes([]byte("client_baselines:\n  a: {applies_to: [app], " + key + ": }\n"))
		if err != nil {
			assert.NotContains(t, err.Error(), "unknown key")
		}
	}
}
