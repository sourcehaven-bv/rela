package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// conflictedBody is a ticket whose sides disagree on the body only.
const conflictedBody = `<<<<<<< HEAD
---
id: TKT-001
type: ticket
title: Same
---
Adopted text.
=======
---
id: TKT-001
type: ticket
title: Same
---
Rewritten text.
>>>>>>> incoming
`

// TestV1ConflictResolve_BodyFieldGate pins TKT-263EZCV on conflict
// resolution: a role whose `fields:` block does not name the body cannot
// choose a side's body, because that rewrites the body of the other side.
func TestV1ConflictResolve_BodyFieldGate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fields   []acl.FieldGrant
		wantCode int
	}{
		{name: "block without the body", fields: []acl.FieldGrant{{Field: "title"}}, wantCode: http.StatusForbidden},
		{name: "block naming the body",
			fields: []acl.FieldGrant{{Field: "title"}, {Field: acl.ContentField}}, wantCode: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			role := acl.RoleDef{
				Read: []string{"ticket"}, Update: []string{"ticket"}, Permissions: []string{acl.PermGitSync},
				Fields: map[string][]acl.FieldGrant{"ticket": tc.fields},
			}
			app, root, d, _ := newConflictACLApp(t, &acl.Policy{
				Roles:       map[string]acl.RoleDef{"resolver": role},
				Assignments: map[string]string{"alice": "resolver"},
			}, func(app *App) {
				seedEntity(app, &entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "Same"}})
			})
			resolver, err := affordances.New(app.State().Meta, storeRelationLookup{st: app.store}, d)
			if err != nil {
				t.Fatalf("affordances.New: %v", err)
			}
			setTestResolver(t, app, &policyResolver{inner: resolver})
			path := writeProjectFile(t, root, "entities/ticket/TKT-001.md", conflictedBody)

			rec := httptest.NewRecorder()
			app.write.handleV1ConflictResolve(rec, asAlice(t, d, httptest.NewRequest(http.MethodPost,
				"/api/v1/_conflicts/resolve",
				strings.NewReader(`{"path":"entities/ticket/TKT-001.md","content_choice":"theirs"}`))))

			if rec.Code != tc.wantCode {
				t.Fatalf("resolve = %d, want %d: %s", rec.Code, tc.wantCode, rec.Body)
			}
			got, _ := os.ReadFile(path)
			if tc.wantCode == http.StatusForbidden {
				if string(got) != conflictedBody {
					t.Error("refused resolve rewrote the file")
				}
				if !strings.Contains(rec.Body.String(), "field-affordance:read-only:_content") {
					t.Errorf("403 body = %s, want the _content rule", rec.Body)
				}
			}
		})
	}
}
