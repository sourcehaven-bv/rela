package affordances_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
)

// conditionalWorldPolicy gives every kind of role of [fieldWorld] a
// conditional `read:` (TKT-3X3P163): global with and without a `visible:`
// block, through a group, and conferred by a role relation. On pages one
// face is read on every row and the other under a condition.
const conditionalWorldPolicy = `
roles:
  everyone:
    read: [project]
  staff:
    read:
      - {type: ticket, when: "entity.status == 'open'"}
      - page@published
      - {type: page@draft, when: "entity.status == 'open'"}
    update:
      - {type: ticket, when: "entity.assignee == 'bob'"}
    fields:
      ticket:
        - field: title
    visible:
      ticket:
        - field: status
        - field: assignee
        - field: title
          when: "entity.assignee == 'bob'"
      page:
        - field: status
        - field: title
  reader:
    read:
      - {type: ticket, when: "entity.status == 'done'"}
  auditor:
    read:
      - {type: ticket, when: "entity.status == 'done'"}
    visible:
      ticket:
        - field: status
        - field: secret
  owner:
    read:
      - {type: ticket, when: "entity.status == 'open'"}
      - {type: page, when: "entity.status == 'open'"}
    visible:
      ticket:
        - field: status
        - field: code
  watcher:
    read:
      - {type: ticket, when: "entity.status == 'done'"}
  pubreader:
    read: [page@published]
assignments: {alice: staff, bob: staff, rita: reader, pia: pubreader, audit-team: auditor}
role_relations:
  owner-of: {confers: owner}
  watches: {confers: watcher}
inherit_roles_through: [belongs-to]
`

// TestRowGrants_RemoveFollowsTheDeleteCondition pins that the relation
// verdicts of a conditional role match the write gate: creating a link needs
// the `update:` condition and removing one the `delete:` condition.
func TestRowGrants_RemoveFollowsTheDeleteCondition(t *testing.T) {
	t.Parallel()
	w := newFieldWorld(t, `
roles:
  staff:
    read: [ticket]
    create: [ticket]
    update: [{type: ticket, when: "entity.assignee == 'bob'"}]
    delete: [{type: ticket, when: "entity.status == 'open'"}]
    relations:
      ticket: [{relation: belongs-to}]
assignments: {alice: staff}
`)
	ctx := w.ctxFor(t, "alice")
	req, err := w.decl.RequestFrom(ctx)
	require.NoError(t, err)
	seen := map[[2]bool]bool{}
	for id, row := range w.tickets {
		allows := func(op acl.Op) bool {
			return req.AuthorizeWrite(ctx, acl.WriteRequest{Op: op, Subject: acl.RelationSubject{
				Type: "belongs-to", FromType: "ticket", FromID: id,
			}}).Allow
		}
		got := [2]bool{true, true}
		if v, listed := w.resolver.RelationVerdicts(ctx, row).Types["belongs-to"]; listed {
			got = [2]bool{v.Creatable, v.Removable}
		}
		require.Equal(t, [2]bool{allows(acl.OpCreate), allows(acl.OpDelete)}, got, "link and unlink from %s", id)
		seen[got] = true
	}
	require.GreaterOrEqual(t, len(seen), 3, "the tickets must cover create and remove apart")
}

func TestRowGrants_SearchScopeAgreesWithFieldVerdicts(t *testing.T) {
	t.Parallel()
	requireScopeAgrees(t, newFieldWorld(t, conditionalWorldPolicy+`
client_baselines:
  apps:
    applies_to: [app]
    redact: {ticket: [title]}
`))
}

// TestRowGrants_FieldVisibleOnEveryRow pins that the filter rule never says
// yes while a row the principal reads hides the field.
func TestRowGrants_FieldVisibleOnEveryRow(t *testing.T) {
	t.Parallel()
	w := newFieldWorld(t, conditionalWorldPolicy)
	for _, user := range []string{"alice", "bob", "carol", "dave", "rita", "pia"} {
		ctx := w.ctxFor(t, user)
		req, err := w.decl.RequestFrom(ctx)
		require.NoError(t, err)
		for _, row := range append(w.pages, w.tickets["T-1"], w.tickets["T-2"], w.tickets["T-3"], w.tickets["T-4"]) {
			readable, err := req.PermitsReadFace(ctx, row.Type, row.ID, row.Face)
			require.NoError(t, err)
			if !readable {
				continue
			}
			for _, f := range hiddenFields(w.resolver.FieldVerdicts(ctx, row)) {
				require.False(t, w.resolver.FieldVisibleOnEveryRow(ctx, row.Type, f),
					"%s filters %s on %s, which hides it", user, f, row.ID)
			}
		}
	}
	require.True(t, w.resolver.FieldVisibleOnEveryRow(w.ctxFor(t, "pia"), "page", "secret"),
		"a role without a block shows every field where it reads")
}

// TestRowGrants_FieldBlocksNeedTheCondition pins that a role's `fields:` and
// `visible:` grants count only where its own conditions hold.
func TestRowGrants_FieldBlocksNeedTheCondition(t *testing.T) {
	t.Parallel()
	w := newFieldWorld(t, conditionalWorldPolicy)
	ctx := w.ctxFor(t, "alice")
	writable := func(id, field string) bool {
		v, listed := w.resolver.FieldVerdicts(ctx, w.tickets[id]).Writable[field]
		return !listed || v
	}
	require.True(t, writable("T-3", "title"), "open and assigned to bob: both conditions hold")
	require.False(t, writable("T-3", "code"), "the block does not list it")
	require.False(t, writable("T-1", "title"), "the update condition fails")
	require.False(t, writable("T-2", "title"), "the read condition fails")

	fresh := ticket("", nil)
	created := w.resolver.CreateFieldVerdicts(ctx, fresh).Writable
	v, listed := created["title"]
	require.True(t, !listed || v, "a new row has no stored values to judge")

	past := w.resolver.FieldVerdicts(affordances.WithHistoricalSubject(ctx), w.tickets["T-3"])
	require.Contains(t, hiddenFields(past), "status", "a past version judges no condition")
}

// TestFieldVisibleOnEveryRow_ConferredRoleHides pins that a role conferred on
// single rows counts beside a global role that reads the type, also in a
// policy without conditions: the owner's draft hides the secret.
func TestFieldVisibleOnEveryRow_ConferredRoleHides(t *testing.T) {
	t.Parallel()
	w := newFieldWorld(t, `
roles:
  pubreader:
    read: [page@published]
  owner:
    read: [page]
    visible: {page: [{field: title}]}
assignments: {alice: pubreader}
role_relations:
  owner-of: {confers: owner}
`)
	ctx := w.ctxFor(t, "alice")
	require.False(t, w.resolver.FieldVisibleOnEveryRow(ctx, "page", "secret"))
	require.True(t, w.resolver.FieldVisibleOnEveryRow(ctx, "page", "title"))
}
