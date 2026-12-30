package entitymanager

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestProjectionSelection(t *testing.T) {
	cfg := &metamodel.CopyProjection{Payload: "values"}
	for _, tc := range []struct {
		name, keys       string
		invalid, refresh bool
		want             string
	}{
		{"required", `["city"]`, true, false, ""},
		{"duplicate", `["name","name"]`, true, false, ""},
		{"unlisted", `["name","private"]`, true, false, ""},
		{"frozen", `["name","city"]`, false, false, "Utrecht"},
		{"refresh", `["name","city"]`, false, true, "Groningen"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := entity.New("R", "report")
			source.SetString("values", tc.keys)
			prior := entity.New("R", "report")
			prior.SetString("values", `[{"key":"city","label":"City","value":"Utrecht"}]`)
			plan := &copyPlan{source: source, existing: prior, entity: entity.New("R", "report"), request: CopyRequest{Preview: true, RefreshSnapshots: tc.refresh}}
			set := projectionSet{items: []projectionValue{{"name", "Name", "Acme"}, {"city", "City", "Groningen"}}, fields: map[string]metamodel.ProjectionField{"name": {Required: true}, "city": {Mode: "snapshot"}}}
			err := set.render(plan, cfg)
			if tc.invalid {
				require.ErrorIs(t, err, ErrProjection)
				return
			}
			require.NoError(t, err)
			result := plan.entity.GetString("values")
			require.Contains(t, result, tc.want)
			plan.request.Preview = false
			require.ErrorIs(t, set.render(plan, cfg), ErrSnapshotConflict)
			plan.request.ExpectedProjection = result
			require.NoError(t, set.render(plan, cfg))
		})
	}
}

func TestVerifyExpectedEdition(t *testing.T) {
	n := 3
	p := copyPlan{expected: &n, def: metamodel.CopyDef{Snapshot: &metamodel.CopySnapshot{Stage: "verify", Projection: &metamodel.CopyProjection{Sequence: "edition"}}}}
	src := entity.New("R-1", "report")
	target := entity.New("R-1", "report")
	src.Properties["edition"] = 4
	require.ErrorIs(t, p.assignSnapshot(src, target), ErrSnapshotConflict)
	n = 4
	require.NoError(t, p.assignSnapshot(src, target))
}
