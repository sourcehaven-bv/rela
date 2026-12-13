package cli

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// TestAuditUnsetRowGrants pins that A18 counts what the store calls empty: a
// date that YAML decoded to a time is a value, an absent or empty one is not.
func TestAuditUnsetRowGrants(t *testing.T) {
	st, ctx := memstore.New(), context.Background()
	for id, until := range map[string]any{
		"P-1": time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), "P-2": "2027-01-01", "P-3": "", "P-4": nil,
	} {
		e := entity.New(id, "plan")
		if until != nil {
			e.Properties["until"] = until
		}
		require.NoError(t, st.CreateEntity(ctx, e))
	}
	findings, err := auditUnsetRowGrants(ctx, st, &acl.Policy{Roles: map[string]acl.RoleDef{"r": {Rows: []acl.RowGrant{{
		Verb: acl.VerbRead, Entry: "plan", When: "entity.until >= today()",
		Condition: &acl.GrantCondition{Terms: []acl.GrantTerm{{Property: "until"}}},
	}}}}})
	require.NoError(t, err)
	require.Len(t, findings, 1)
	require.Contains(t, findings[0].Detail, `2 row(s) of "plan" have no value for "until"`)
}
