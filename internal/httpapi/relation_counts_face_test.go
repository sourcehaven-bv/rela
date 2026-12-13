package httpapi

import (
	"net/http"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// TestPatchRelations_IdentityLinkCountsEdgesPerFace pins has_relation in a
// relation grant on a faced source. An identity-scoped link is judged on
// every face row, and each row counts its own content-scoped edges, never
// another face's. So a cites edge on the draft alone lets the draft pass and
// the published face deny, and the link is refused.
func TestPatchRelations_IdentityLinkCountsEdgesPerFace(t *testing.T) {
	readAll := []string{"feature", "policy"}
	grant := acl.RelationGrant{Relation: "implements", When: "has_relation(entity, 'cites')"}
	body := `{"implements":{"add":[{"type":"feature","id":"FEAT-1"}]}}`
	for _, tc := range []struct {
		name  string
		faces []entity.Face
		want  int
	}{
		{"cites on draft only", []entity.Face{"draft"}, http.StatusForbidden},
		{"cites on published only", []entity.Face{"published"}, http.StatusForbidden},
		{"cites on both faces", []entity.Face{"draft", "published"}, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, d := policyGrantsApp(t, readAll, []acl.RelationGrant{grant}, "ok")
			for _, face := range tc.faces {
				if _, err := app.store.CreateRelation(t.Context(),
					entity.RelationKey{From: "POL-1", FromFace: face, Type: "cites", To: "FEAT-2"},
					&store.RelationData{}); err != nil {
					t.Fatal(err)
				}
			}
			rec := patchRelationsAs(t, app, d, "policy", "policys", "POL-1@published", body)
			if rec.Code != tc.want {
				t.Fatalf("PATCH = %d %s, want %d", rec.Code, rec.Body, tc.want)
			}
		})
	}
}
