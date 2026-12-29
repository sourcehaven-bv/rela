package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func singularFeature(meta *metamodel.Metamodel) {
	rel := meta.Relations["implements"]
	rel.MaxOutgoing = new(1)
	meta.Relations["implements"] = rel
}

func TestTablePathVisibility(t *testing.T) {
	for _, test := range []struct {
		name                            string
		hiddenRow, hiddenField, missing bool
		want                            []string
	}{
		{"visible", false, false, false, []string{"feature value"}},
		{"withheld", true, false, false, nil},
		{"redacted", false, true, false, nil},
		{"absent", false, false, true, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			app := newTestAppV1(t)
			state := app.State()
			singularFeature(state.Meta)
			if test.hiddenField {
				setTestResolver(t, app, fakeResolver{fv: FieldVerdicts{Visible: map[string]bool{"title": false}}})
			}
			row := &entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "ticket title"}}
			seedEntity(app, row)
			seedEntity(app, &entity.Entity{ID: "FEAT-001", Type: "feature", Properties: map[string]any{"title": "feature value"}})
			if !test.missing {
				seedRelation(app, entity.NewRelation(row.ID, "implements", "FEAT-001"))
			}
			read := []string{"ticket"}
			if !test.hiddenRow {
				read = append(read, "feature")
			}
			d := mustNewACL(t, &acl.Policy{Roles: map[string]acl.RoleDef{"viewer": {Read: read}}, Assignments: map[string]string{"alice": "viewer"}}, app.store)
			setTestACL(t, app, d)
			section := ViewSection{Display: "table", Columns: []ListColumn{{Property: "implements.title"}}}
			var data SectionData
			app.views.buildTableSection(gateCtxFor(aliceCtx(), t, d), app.views.schema(), section, []*entity.Entity{row}, &data)
			require.Len(t, data.Rows, 1)
			cell := data.Rows[0].Cells[0]
			require.Equal(t, "string", cell.PropType)
			require.Equal(t, test.want, cell.Values)
			require.Empty(t, section.Columns[0].Relation)
		})
	}
}

func TestQueryBudget_TablePath(t *testing.T) {
	cost, detail := readsFor(t, func(t *testing.T, app *App, d *acl.Declarative, ctx context.Context) {
		t.Helper()
		state := app.State()
		singularFeature(state.Meta)
		view := state.Cfg.Views["ticket"]
		view.Sections[0].Columns[1] = ListColumn{Property: "implements.title"}
		rec := viewsAs(ctx, t, app, d, "ticket", "TKT-0001")
		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Body.String(), "Feature ")
		require.Contains(t, rec.Body.String(), "implements.title")
	})
	assertBudget(t, "related property", cost, viewSectionBudget, detail)
}
