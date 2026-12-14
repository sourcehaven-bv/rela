package aclaudit_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/aclaudit"
)

func TestCheckProposingTasks(t *testing.T) {
	t.Parallel()
	assert.Empty(t, aclaudit.CheckProposingTasks(nil))
	got := aclaudit.CheckProposingTasks([]aclaudit.ProposingTask{{Name: "sync", External: true}, {Name: "tidy"}})
	require.Len(t, got, 2)
	assert.Equal(t, "sync", got[0].Subject)
	assert.Contains(t, got[0].Detail, "acts at once")
	assert.NotContains(t, got[1].Detail, "acts at once")
	assert.False(t, aclaudit.HasAtLeast(got, aclaudit.Low), "a fact must not fail --fail-on=any")
}

func TestAudit_ProposingBaseline(t *testing.T) {
	t.Parallel()
	p, err := acl.LoadPolicyBytes([]byte(`
roles:
  editor: {read: [ticket]}
client_baselines:
  agents: {applies_to: [agent], writes: propose}
  apps: {applies_to: [app], writes: live, deny_write: [ticket]}
`))
	require.NoError(t, err)
	var subjects []string
	for _, f := range aclaudit.Audit(p, nil, nil) {
		if f.Rule == "A17-baseline-proposes" {
			subjects = append(subjects, f.Subject)
		}
		assert.NotEqual(t, "A11-inert-baseline", f.Rule, "propose alone is a restriction")
	}
	assert.Equal(t, []string{"agents"}, subjects)
}
