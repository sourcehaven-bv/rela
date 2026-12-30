package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/output"
)

func TestACLCanCompare(t *testing.T) {
	svc := aclTestServices(t, whoCanMeta(), whoCanPolicy)
	seedWhoCanGraph(t, svc)
	path := filepath.Join(svc.Paths.Root, "candidate.yaml")
	policy := strings.Replace(whoCanPolicy, "PERS-ALICE", "PERS-GHOST", 1)
	require.NoError(t, os.WriteFile(path, []byte(policy), 0600))
	for _, tc := range []struct {
		principal, change  string
		current, candidate bool
	}{
		{"PERS-ALICE", "lost", true, false},
		{"PERS-GHOST", "gained", false, true},
		{"PERS-BOB", "unchanged", true, true},
	} {
		t.Run(tc.change, func(t *testing.T) {
			buf := withOutput(t, output.FormatJSON)
			cmd := ACLCanCmd{Principal: tc.principal, Verb: "read", Entity: "INC-042", Compare: "candidate.yaml"}
			err := cmd.Run(context.Background(), svc)
			require.Equal(t, tc.current, err == nil)
			var got policyComparison
			require.NoError(t, json.Unmarshal(buf.Bytes(), &got), buf.String())
			require.Equal(t, tc.change, got.Change)
			require.Equal(t, tc.current, got.Current.Allowed)
			require.Equal(t, tc.candidate, got.Candidate.Allowed)
		})
	}
	buf := withOutput(t, output.FormatTable)
	cmd := ACLCanCmd{Principal: "PERS-ALICE", Verb: "read", Entity: "INC-042", Compare: "candidate.yaml"}
	require.NoError(t, cmd.Run(context.Background(), svc))
	for _, part := range []string{"ALLOW", "via ", "DENY", "Access lost"} {
		require.Contains(t, buf.String(), part)
	}
	active, err := os.ReadFile(filepath.Join(svc.Paths.Root, "acl.yaml"))
	require.NoError(t, err)
	require.Equal(t, whoCanPolicy, string(active))
}

func TestACLCanCompareInvalid(t *testing.T) {
	svc := aclTestServices(t, whoCanMeta(), whoCanPolicy)
	seedWhoCanGraph(t, svc)
	buf := withOutput(t, output.FormatJSON)
	cmd := ACLCanCmd{Principal: "PERS-ALICE", Verb: "read", Entity: "INC-042", Compare: "candidate.yaml"}
	for _, policy := range []string{"", "roles: [", "user_entity_type: person\nprincipal_property: missing\n" + whoCanPolicy, whoCanPolicy} {
		if policy != "" {
			require.NoError(t, os.WriteFile(filepath.Join(svc.Paths.Root, cmd.Compare), []byte(policy), 0600))
		}
		if policy == whoCanPolicy {
			require.NoError(t, os.Remove(filepath.Join(svc.Paths.Root, "acl.yaml")))
		}
		require.Error(t, cmd.Run(context.Background(), svc))
		require.Empty(t, buf.String())
	}
}

func overlayACLConfig(t *testing.T, svc *readServices, loader config.Loader) {
	t.Helper()
	combined, err := config.NewLayered(loader, svc.Config)
	require.NoError(t, err)
	svc.Config = combined
}

func TestACLCanCompareProjectConfig(t *testing.T) {
	meta := whoCanMeta()
	meta.Entities["incident"].Properties["title"] = metamodel.PropertyDef{Type: "string"}
	svc := aclTestServices(t, meta, "")
	seedWhoCanGraph(t, svc)
	overlayACLConfig(t, svc, aclTestServices(t, meta, whoCanPolicy).Config)
	buf := withOutput(t, output.FormatJSON)
	cmd := ACLCanCmd{Principal: "PERS-ALICE", Verb: "read", Entity: "INC-042", Compare: "candidate.yaml"}
	const invalid = `
roles:
  reader:
    read: [incident]
    visible:
      incident:
        - field: title
          when: "entity.title == 'A' or entity.title == 'B'"
`
	require.NoError(t, os.WriteFile(filepath.Join(svc.Paths.Root, cmd.Compare), []byte(invalid), 0600))
	require.ErrorContains(t, cmd.Run(context.Background(), svc), "cannot be answered by a store query")
	require.Empty(t, buf.String())
	require.NoError(t, os.WriteFile(filepath.Join(svc.Paths.Root, cmd.Compare), []byte(whoCanPolicy), 0600))
	require.NoError(t, cmd.Run(context.Background(), svc))
	require.Contains(t, buf.String(), "unchanged")
}
