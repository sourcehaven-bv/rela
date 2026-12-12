//go:build !postgres && !memorybackend && !sqlite

// fsstore-only for the reason fieldredaction_test.go gives: the fixture is
// markdown written to disk.

package appbuild_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/comments"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

const watchersMetamodel = `version: "1.0"
piles:
  notifications:
    name: Notifications
    icon: bell
    read_state: true
    on_repeat: bump
    reasons:
      status: changed the status
      assigned: assigned you
      commented: commented
comments:
  enabled: true
  on: [task]
entities:
  task:
    label: Task
    plural: tasks
    id_type: manual
    properties:
      status:
        type: string
  person:
    label: Person
    plural: people
    id_type: manual
    properties:
      email:
        type: string
        unique: true
relations:
  responsible-for:
    from: [person]
    to: [task]
    inverse: {id: assignee-of}
  watched-by:
    from: [task]
    to: [person]
`

const watchersFlows = `triggers:
  task-status:
    on: {entity: task, property: status}
    outputs:
      - notify: {pile: notifications, reason: status, to: [{via: assignee-of}, {via: watched-by}]}
  assigned:
    on: {entity: person, relation_created: responsible-for}
    outputs:
      - notify: {pile: notifications, reason: assigned, about: target, to: {end: source}}
  commented:
    on: {entity: task, commented: true}
    outputs:
      - notify: {pile: notifications, reason: commented, to: [{via: assignee-of}, {via: watched-by}]}
`

// The watcher setup of TKT-OQQ48UH, end to end on the wired services:
// assignees and watchers hear of a status change and a comment, a person
// hears they were assigned, and nobody hears of their own action.
func TestNotify_WatchersAndAssignees(t *testing.T) {
	root := t.TempDir()
	writeMetamodelBody(t, root, watchersMetamodel)
	writeProjectFile(t, root, "flows.yaml", watchersFlows)
	writePolicy(t, root, strings.Replace(pileLifecyclePolicy, "assignments:\n",
		"  people-only:\n    read: [person]\nassignments:\n", 1)+`  P-1: admin
  P-2: admin
  P-3: admin
  P-4: admin
  P-5: people-only
`)
	writeFile(t, filepath.Join(root, "entities", "tasks", "T-1.md"), "---\nid: T-1\ntype: task\nstatus: open\n---\n")
	for _, p := range []string{"P-1", "P-2", "P-3", "P-4", "P-5"} {
		writeFile(t, filepath.Join(root, "entities", "people", p+".md"),
			"---\nid: "+p+"\ntype: person\nemail: "+p+"@example.com\n---\n")
	}
	writeFile(t, filepath.Join(root, "relations", "P-1--responsible-for--T-1.md"),
		"---\nfrom: P-1\nrelation: responsible-for\nto: T-1\n---\n")
	writeFile(t, filepath.Join(root, "relations", "T-1--watched-by--P-2.md"),
		"---\nfrom: T-1\nrelation: watched-by\nto: P-2\n---\n")
	writeFile(t, filepath.Join(root, "relations", "T-1--watched-by--P-5.md"),
		"---\nfrom: T-1\nrelation: watched-by\nto: P-5\n---\n")

	svc, err := appbuildOnDisk(t, root)
	require.NoError(t, err)
	defer svc.Close()

	as := func(id string) context.Context {
		return boundAs(t, svc, principal.Principal{User: id, RawUser: id + "@example.com", Tool: principal.ToolCLI})
	}
	items := func(id string) []string {
		t.Helper()
		p, pErr := svc.Piles().ByKey(as(id), "notifications")
		require.NoError(t, pErr)
		var out []string
		for _, it := range p.Items {
			out = append(out, it.Ref.ID+" "+it.Reason+" by "+it.Actor)
		}
		return out
	}

	_, err = svc.EntityManager().PatchEntity(as("P-3"), "T-1",
		entity.Patch{Properties: map[string]any{"status": "done"}})
	require.NoError(t, err)
	require.Equal(t, []string{"T-1 status by P-3"}, items("P-1"), "the assignee")
	require.Equal(t, []string{"T-1 status by P-3"}, items("P-2"), "the watcher")
	require.Empty(t, items("P-3"), "the actor")
	require.Equal(t, []string{"T-1 status by P-3"}, items("P-5"), "stored for a watcher who may not read the task")
	_, readErr := svc.GatedReads().Reader.Resolve(as("P-5"), "T-1")
	require.Error(t, readErr, "the pile read gate hides the item from that watcher")

	_, err = svc.EntityManager().CreateRelation(as("P-3"),
		entity.RelationKey{From: "P-4", Type: "responsible-for", To: "T-1"}, entity.RelationOptions{})
	require.NoError(t, err)
	require.Equal(t, []string{"T-1 assigned by P-3"}, items("P-4"), "the new assignee")
	_, err = svc.EntityManager().CreateRelation(as("P-3"),
		entity.RelationKey{From: "P-3", Type: "responsible-for", To: "T-1"}, entity.RelationOptions{})
	require.NoError(t, err)
	require.Empty(t, items("P-3"), "assigning yourself")

	_, err = svc.Comments().Add(as("P-2"), comments.Target{Type: "task", ID: "T-1"},
		comments.AddRequest{Anchor: comments.Anchor{Kind: comments.AnchorProperty, Ref: "status"}, Body: "looks good"})
	require.NoError(t, err)
	require.Equal(t, []string{"T-1 commented by P-2"}, items("P-1"), "on_repeat: bump moves the one item up with the new reason")
	require.Equal(t, []string{"T-1 commented by P-2"}, items("P-3"))
	require.Equal(t, []string{"T-1 commented by P-2"}, items("P-4"))
	require.Equal(t, []string{"T-1 status by P-3"}, items("P-2"), "the author")
}
