package appbuild_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

const notifyMetamodel = `version: "1.0"
piles:
  inbox:
    name: Notifications
    icon: bell
    read_state: true
    reasons:
      done: completed a task
entities:
  project:
    label: Project
    plural: projects
    id_type: manual
    properties:
      owner:
        type: string
  task:
    label: Task
    plural: tasks
    id_type: manual
    properties:
      status:
        type: string
  team:
    label: Team
    plural: teams
    id_type: manual
    properties:
      owner:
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
  part-of:
    from: [task]
    to: [project, team]
`

const notifyFlows = `triggers:
  tell-owner:
    on:
      entity: [task]
      property: status
      becomes: done
    outputs:
      - notify: {pile: inbox, reason: done, to: {via: part-of, type: project, property: owner}}
`

// The declarative common case: a task of a project is completed by someone
// else, and the project owner gets a notification. The owner completing
// their own task gets none.
func TestNotify_ProjectOwnerLearnsOfCompletedTask(t *testing.T) {
	root := t.TempDir()
	writeMetamodelBody(t, root, notifyMetamodel)
	writeProjectFile(t, root, "flows.yaml", notifyFlows)
	writePolicy(t, root, pileLifecyclePolicy+`  P-1: admin
  P-2: admin
  P-3: admin
`)
	svc, err := appbuildOnDisk(t, root)
	require.NoError(t, err)
	defer svc.Close()
	seedEntity(t, svc, "PRJ-1", "project", map[string]any{"owner": "P-1"})
	for _, id := range []string{"T-1", "T-2"} {
		seedEntity(t, svc, id, "task", map[string]any{"status": "open"})
		seedRelation(t, svc, id, "part-of", "PRJ-1")
	}
	// T-1 is also part of a team; its owner is no project owner and hears nothing.
	seedEntity(t, svc, "TEAM-1", "team", map[string]any{"owner": "P-3"})
	seedRelation(t, svc, "T-1", "part-of", "TEAM-1")
	seedEntity(t, svc, "P-3", "person", map[string]any{"email": "lead@example.com"})
	seedEntity(t, svc, "P-1", "person", map[string]any{"email": "owner@example.com"})
	seedEntity(t, svc, "P-2", "person", map[string]any{"email": "worker@example.com"})

	owner := boundAs(t, svc, principal.Principal{User: "P-1", RawUser: "owner@example.com", Tool: principal.ToolCLI})
	worker := boundAs(t, svc, principal.Principal{User: "P-2", RawUser: "worker@example.com", Tool: principal.ToolCLI})

	done := entity.Patch{Properties: map[string]any{"status": "done"}}
	_, err = svc.EntityManager().PatchEntity(worker, "T-1", done)
	require.NoError(t, err)
	_, err = svc.EntityManager().PatchEntity(owner, "T-2", done)
	require.NoError(t, err)

	inbox, err := svc.Piles().ByKey(owner, "inbox")
	require.NoError(t, err)
	require.Equal(t, []entity.Ref{{ID: "T-1"}}, inbox.Refs(), "only the task someone else completed")
	require.Equal(t, "P-2", inbox.Items[0].Actor)
	require.Equal(t, "done", inbox.Items[0].Reason)
	require.False(t, inbox.Items[0].Read())

	mine, err := svc.Piles().ByKey(worker, "inbox")
	require.NoError(t, err)
	require.Empty(t, mine.Items)

	lead := boundAs(t, svc, principal.Principal{User: "P-3", RawUser: "lead@example.com", Tool: principal.ToolCLI})
	theirs, err := svc.Piles().ByKey(lead, "inbox")
	require.NoError(t, err)
	require.Empty(t, theirs.Items, "to.type: project keeps the team owner out")
}
