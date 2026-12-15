package appbuild_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// TestValidateACLPolicy_RowGrants pins what a `when:` on a read, update or
// delete entry may say (TKT-3X3P163).
func TestValidateACLPolicy_RowGrants(t *testing.T) {
	t.Parallel()
	meta, err := metamodel.Parse([]byte(`version: "1.0"
types:
  privacy: {values: [private, team]}
entities:
  ticket:
    label: Ticket
    plural: tickets
    id_prefix: "TKT-"
    properties:
      title: {type: string}
      privacy: {type: privacy}
      open_until: {type: date}
      size: {type: integer}
      done: {type: boolean}
      tags: {type: string, list: true}
      children: {type: string, rollup: {via: parent-of, pick: title, latest_by: open_until}}
relations:
  parent-of: {label: parent of, from: [ticket], to: [ticket]}
`))
	require.NoError(t, err)
	for _, tc := range []struct {
		when string
		ok   bool
	}{
		{"entity.privacy == 'team'", true},
		{"entity.privacy == 'team' and entity.open_until >= today()", true},
		{"entity.open_until >= '2026-12-31'", true},
		{"entity.privacy == 'teem'", false},
		{"entity.privacy != 'private'", false},
		{"entity.privacy == ''", false},
		{"entity.privacy == 'team' or entity.title == 'x'", false},
		{"not (entity.privacy == 'team')", false},
		{"entity.nope == 'team'", false},
		{"entity.size == 3", false},
		{"entity.done == true", false},
		{"entity.tags == 'a'", false},
		{"entity.children == 'a'", false},
		{"entity.title == current_user.title", false},
		{"is_current_user(entity.title)", false},
		{"related(entity, 'parent-of')", false},
		{"edge.privacy == 'team'", false},
	} {
		t.Run(tc.when, func(t *testing.T) {
			t.Parallel()
			for _, verb := range []acl.Verb{acl.VerbRead, acl.VerbUpdate, acl.VerbDelete} {
				role := acl.RoleDef{Rows: []acl.RowGrant{{Verb: verb, Entry: "ticket", When: tc.when}}}
				if verb != acl.VerbRead {
					role.Read = []string{"ticket"}
				}
				p := &acl.Policy{Roles: map[string]acl.RoleDef{"member": role}}
				if err := appbuild.ValidateACLPolicy(p, meta); (err == nil) != tc.ok {
					t.Errorf("ValidateACLPolicy of %s: %v, want ok = %v", verb, err, tc.ok)
				}
			}
		})
	}
}
