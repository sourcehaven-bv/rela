package aclaudit

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
)

func TestAudit_A19_RowGrantPropertyWritable(t *testing.T) {
	t.Parallel()
	p, err := acl.LoadPolicyBytes([]byte(`
roles:
  member:
    read: [{type: ticket, when: "entity.privacy == 'team'"}]
    update: [ticket]
  editor:
    read: [ticket]
    update: [ticket]
    fields: {ticket: [{field: title}]}
  mover:
    read: [ticket]
    update: [ticket]
    fields: {ticket: [{field: privacy}]}
  sometimes:
    read: [ticket]
    update: [ticket]
    fields: {ticket: [{field: privacy, when: "entity.status == 'draft'"}]}
  viewer:
    read: [ticket]
`))
	require.NoError(t, err)
	acltest.CompileRowConditions(t, p)
	require.Equal(t, map[string][]string{"ticket": {"privacy"}}, RowGrantProperties(p))

	var subjects []string
	for _, f := range Audit(p, nil, allPerms{}) {
		if f.Rule == "A19-row-grant-property-writable" {
			subjects = append(subjects, f.Subject)
		}
	}
	require.Equal(t, []string{"member", "mover", "sometimes"}, subjects)
}

// TestAudit_ConditionalEntriesAreChecked pins that the checks on grant
// entries see a conditional entry like a plain one.
func TestAudit_ConditionalEntriesAreChecked(t *testing.T) {
	t.Parallel()
	p, err := acl.LoadPolicyBytes([]byte(`
roles:
  member:
    read: [{type: "ticket@nowhere", when: "entity.privacy == 'team'"}]
    delete: [{type: "ticket@nowhere", when: "entity.privacy == 'team'"}]
`))
	require.NoError(t, err)
	var rules []string
	for _, f := range Audit(p, fakeMetamodel{types: map[string]bool{"ticket": true}}, allPerms{}) {
		rules = append(rules, f.Rule)
	}
	require.Contains(t, rules, "B11-undeclared-face")
}
