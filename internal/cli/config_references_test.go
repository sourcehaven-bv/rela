package cli

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/output"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

func referenceServices(t *testing.T, app string) *readServices {
	t.Helper()
	mm, err := metamodel.Parse([]byte(`version: "1.0"
entities:
  task:
    label: Task
    aliases: [job]
    id_prefix: "TASK-"
    properties:
      title: {type: string}
      status: {type: string}
`))
	require.NoError(t, err)
	files := storage.NewMemFS()
	require.NoError(t, files.MkdirAll("/p", 0755))
	if app != "" {
		require.NoError(t, files.WriteFile("/p/app.yaml", []byte(app), 0644))
	}
	return &readServices{Meta: mm, Config: config.NewFSLoader(files, "/p")}
}

func TestConfigReferences(t *testing.T) {
	svc := referenceServices(t, `lists:
  tasks:
    entity_types: [other, task]
    columns: [{property: status}, {property: title}]
    sort: [{property: status}]
    group_by: status
    filters: [{property: status, operator: eq, value: draft}]
    filter_controls: [{property: status}]
  singleton:
    entity_types: [task]
    columns: [{property: status}]
  unrelated:
    entity_type: other
    columns: [{property: status}]
forms:
  create:
    entity_type: task
    fields: [{property: status}]
  edit:
    entity_type: task
    steps: [{fields: [{property: status}]}]
kanbans:
  work:
    entity_type: task
    column_property: status
    card:
      fields: [{property: status}]
`)
	buf := withOutput(t, output.FormatJSON)
	cmd := ConfigReferencesCmd{Target: "job.status"}
	require.NoError(t, cmd.Run(t.Context(), svc))
	var got referenceReport
	require.NoError(t, json.Unmarshal(buf.Bytes(), &got))
	require.Equal(t, cmd.Target, got.Target)
	require.NotEmpty(t, got.Scope)
	require.Equal(t, []string{
		"app.yaml:forms.create.fields.0.property",
		"app.yaml:forms.edit.steps.0.fields.0.property",
		"app.yaml:kanbans.work.card.fields.0.property",
		"app.yaml:kanbans.work.column_property",
		"app.yaml:lists.singleton.columns.0.property",
		"app.yaml:lists.tasks.columns.0.property",
		"app.yaml:lists.tasks.filter_controls.0.property",
		"app.yaml:lists.tasks.filters.0.property",
		"app.yaml:lists.tasks.group_by",
		"app.yaml:lists.tasks.sort.0.property",
	}, got.Paths)
}

func TestConfigReferencesErrors(t *testing.T) {
	svc := referenceServices(t, "")
	for _, target := range []string{"task", "task.", ".title", "missing.title", "task.missing"} {
		require.Error(t, (&ConfigReferencesCmd{Target: target}).Run(t.Context(), svc))
	}
	buf := withOutput(t, output.FormatTable)
	cmd := ConfigReferencesCmd{Target: "task.title"}
	require.NoError(t, cmd.Run(t.Context(), svc))
	require.Contains(t, buf.String(), "0 direct references")
	require.Error(t, cmd.Run(t.Context(), referenceServices(t, "lists: [")))
}
