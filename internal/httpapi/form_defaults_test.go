package httpapi

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func formDefaultsApp(t *testing.T, form dataentryconfig.Form) *App {
	t.Helper()
	app := assignTestApp(t)
	state := app.State()
	state.Meta.Relations["watches"] = metamodel.RelationDef{From: []string{"todo"}, To: []string{"project"}}
	form.EntityType = "todo"
	state.Cfg.Forms = map[string]dataentryconfig.Form{"new": form, "plain": {EntityType: "todo"}}
	d := mustNewACL(t, &acl.Policy{
		UserEntityType: "project",
		Roles: map[string]acl.RoleDef{
			"reader": {Read: []string{"todo", "project"}},
			"narrow": {Read: []string{"todo"}},
		},
		Assignments: map[string]string{"PRJ-1": "reader", "PRJ-2": "narrow", "nobody": "reader"},
	}, app.store)
	bindAssignACL(t, app, d)
	app.SetPrincipalResolver(EnvPrincipalResolver())
	return app
}

func getFormDefaults(t *testing.T, app *App, query string) (code int, rels map[string]assignRelationOps) {
	t.Helper()
	rec := doRequest(t, app, http.MethodGet, assignPath+query)
	if strings.Contains(rec.Body.String(), "synthetic list failure") {
		t.Fatalf("answer tells the cause: %s", rec.Body)
	}
	var got assignValues
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, got.Relations
}

func TestFormDefaults(t *testing.T) {
	const user = dataentryconfig.AssignUser
	rel := func(name string, def dataentryconfig.RelationDefault) dataentryconfig.FormRelation {
		return dataentryconfig.FormRelation{Relation: name, Default: def}
	}
	project := func(id string) []assignPeer { return []assignPeer{{ID: id, Type: "project"}} }
	tests := []struct {
		name string
		as   string
		rels []dataentryconfig.FormRelation
		want map[string]assignRelationOps
	}{
		{"signed-in user", "PRJ-1", []dataentryconfig.FormRelation{rel("in_project", user)},
			map[string]assignRelationOps{"in_project": {Data: project("PRJ-1")}}},
		{"fixed id on a many relation", "PRJ-1", []dataentryconfig.FormRelation{rel("watches", "PRJ-2")},
			map[string]assignRelationOps{"watches": {Add: project("PRJ-2")}}},
		{"one missing default keeps the other", "PRJ-1",
			[]dataentryconfig.FormRelation{rel("in_project", "PRJ-404"), rel("watches", user)},
			map[string]assignRelationOps{"watches": {Add: project("PRJ-1")}}},
		{"no user entity", "nobody", []dataentryconfig.FormRelation{rel("in_project", user)}, nil},
		{"user entity not readable", "PRJ-2", []dataentryconfig.FormRelation{rel("in_project", user)}, nil},
		{"fixed id not readable", "PRJ-2", []dataentryconfig.FormRelation{rel("in_project", "PRJ-1")}, nil},
		{"fixed id missing", "PRJ-2", []dataentryconfig.FormRelation{rel("in_project", "PRJ-404")}, nil},
		{"fixed id of a type the relation refuses", "PRJ-1",
			[]dataentryconfig.FormRelation{rel("in_project", "TD-1")}, nil},
		{"type the field does not offer", "PRJ-1",
			[]dataentryconfig.FormRelation{{Relation: "in_project", TargetType: "todo", Default: user}}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			forms := map[string]dataentryconfig.Form{
				"flat":  {Relations: tc.rels},
				"steps": {Steps: []dataentryconfig.FormStep{{Title: "One", Relations: tc.rels}}},
			}
			for shape, form := range forms {
				app := formDefaultsApp(t, form)
				t.Setenv(EnvDataEntryUserVar, tc.as)
				code, got := getFormDefaults(t, app, "?form=new")
				if code != http.StatusOK || !reflect.DeepEqual(got, tc.want) {
					t.Errorf("%s: got %d %+v, want 200 %+v", shape, code, got, tc.want)
				}
			}
		})
	}
}

func TestFormDefaults_Requests(t *testing.T) {
	app := formDefaultsApp(t, dataentryconfig.Form{})
	t.Setenv(EnvDataEntryUserVar, "PRJ-1")
	for query, want := range map[string]int{
		"?form=plain":              http.StatusOK,
		"?form=nope":               http.StatusNotFound,
		"?form=plain&list=today":   http.StatusBadRequest,
		"?form=plain&page=project": http.StatusBadRequest,
	} {
		if code, rels := getFormDefaults(t, app, query); code != want || len(rels) != 0 {
			t.Errorf("GET %s: got %d %+v, want %d", query, code, rels, want)
		}
	}
	for _, body := range []string{
		`{"form":"plain","entities":["TD-1"]}`,
		`{"form":"plain","list":"today","entities":["TD-1"]}`,
	} {
		if rec := postJSONThroughRouter(t, app, assignPath, body); rec.Code != http.StatusBadRequest {
			t.Errorf("POST %s: got %d, want 400: %s", body, rec.Code, rec.Body)
		}
	}
}

func TestFormDefaults_FailedRead(t *testing.T) {
	for def, want := range map[dataentryconfig.RelationDefault]int{
		"PRJ-2":                    http.StatusInternalServerError,
		dataentryconfig.AssignUser: http.StatusOK,
	} {
		t.Run(string(def), func(t *testing.T) {
			app := formDefaultsApp(t, dataentryconfig.Form{
				Relations: []dataentryconfig.FormRelation{{Relation: "in_project", Default: def}},
			})
			t.Setenv(EnvDataEntryUserVar, "PRJ-1")
			vr, err := newVisibleReader(failingListStore{app.store}, (&appFamilies{app: app}).scope)
			if err != nil {
				t.Fatal(err)
			}
			app.visibleReader = vr
			if code, rels := getFormDefaults(t, app, "?form=new"); code != want || len(rels) != 0 {
				t.Fatalf("got %d %+v, want %d without defaults", code, rels, want)
			}
		})
	}
}
