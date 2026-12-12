package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// TestFacedAttachment_FaceFieldsBlock pins GitHub #1760 part 2 (TKT-RSVJKS):
// a `fields:` block keyed `ticket@published` lets a role attach a file to the
// published face while every other field of that face stays read-only, and
// leaves the draft face fully writable.
func TestFacedAttachment_FaceFieldsBlock(t *testing.T) {
	app, d := facedAttachmentApp(t, func(st store.Store) *acl.Declarative {
		return mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{
				"signer": {
					Read:   allTicketFaces,
					Update: []string{"ticket@draft", "ticket@published"},
					Fields: map[string][]acl.FieldGrant{"ticket@published": {{Field: "screenshot"}}},
				},
			},
			Assignments: map[string]string{"sam": "signer"},
		}, st)
	})
	resolver, err := affordances.New(app.State().Meta, storeRelationLookup{st: app.store}, d)
	if err != nil {
		t.Fatalf("affordances.New: %v", err)
	}
	setTestResolver(t, app, &policyResolver{inner: resolver})
	sam := principalCtx("sam")

	for _, tc := range []struct {
		name string
		do   func() *httptest.ResponseRecorder
		want int
	}{
		{"upload to the named field on the face", func() *httptest.ResponseRecorder {
			return putAttachmentAs(sam, t, app, d, "TKT-1@published", "screenshot", "signed.txt", []byte("pdf"))
		}, http.StatusOK},
		{"other field on the face is read-only", func() *httptest.ResponseRecorder {
			return patchEntityAs(sam, t, app, d, "ticket", "tickets", "TKT-1@published",
				`{"properties":{"title":"changed"}}`, nil)
		}, http.StatusForbidden},
		{"other face stays writable", func() *httptest.ResponseRecorder {
			return patchEntityAs(sam, t, app, d, "ticket", "tickets", "TKT-1@draft",
				`{"properties":{"title":"changed"}}`, nil)
		}, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rec := tc.do(); rec.Code != tc.want {
				t.Errorf("= %d, want %d (%s)", rec.Code, tc.want, rec.Body)
			}
		})
	}
	if got := attachmentsOf(sam, t, app, d, "TKT-1@published"); len(got) != 1 || got[0] != "signed.txt" {
		t.Errorf("published attachments = %v, want [signed.txt]", got)
	}
}

// TestFaceFieldsBlock_Body pins TKT-263EZCV: a `fields:` block keyed
// `ticket@published` that does not name `_content` keeps the published body
// read-only, resending the unchanged body is no change, the draft body stays
// writable, and the GET marks the body read-only in `_fields`. A block that
// names `_content` opens the body.
func TestFaceFieldsBlock_Body(t *testing.T) {
	signer := func(grants ...acl.FieldGrant) func(store.Store) *acl.Declarative {
		return func(st store.Store) *acl.Declarative {
			return mustNewACL(t, &acl.Policy{
				Roles: map[string]acl.RoleDef{
					"signer": {
						Read:   allTicketFaces,
						Update: []string{"ticket@draft", "ticket@published"},
						Fields: map[string][]acl.FieldGrant{"ticket@published": grants},
					},
				},
				Assignments: map[string]string{"sam": "signer"},
			}, st)
		}
	}
	for _, tc := range []struct {
		name     string
		grants   []acl.FieldGrant
		addr     string
		body     string
		want     int
		readOnly bool
	}{
		{name: "published body is read-only", grants: []acl.FieldGrant{{Field: "screenshot"}},
			addr: "TKT-1@published", body: `{"content":"rewritten"}`, want: http.StatusForbidden, readOnly: true},
		{name: "unchanged body is no change", grants: []acl.FieldGrant{{Field: "screenshot"}},
			addr: "TKT-1@published", body: `{"content":""}`, want: http.StatusOK, readOnly: true},
		{name: "draft body stays writable", grants: []acl.FieldGrant{{Field: "screenshot"}},
			addr: "TKT-1@draft", body: `{"content":"rewritten"}`, want: http.StatusOK},
		{name: "block naming the body opens it",
			grants: []acl.FieldGrant{{Field: "screenshot"}, {Field: acl.ContentField}},
			addr:   "TKT-1@published", body: `{"content":"rewritten"}`, want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, d := facedAttachmentApp(t, signer(tc.grants...))
			resolver, err := affordances.New(app.State().Meta, storeRelationLookup{st: app.store}, d)
			if err != nil {
				t.Fatalf("affordances.New: %v", err)
			}
			setTestResolver(t, app, &policyResolver{inner: resolver})
			sam := principalCtx("sam")

			rec := getEntityAs(sam, t, app, d, "ticket", "tickets", tc.addr, "")
			var got struct {
				Fields map[string]struct {
					Writable *bool `json:"writable"`
				} `json:"_fields"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode GET: %v (%s)", err, rec.Body)
			}
			w := got.Fields[acl.ContentField].Writable
			if readOnly := w != nil && !*w; readOnly != tc.readOnly {
				t.Errorf("_fields._content read-only = %v, want %v (%s)", readOnly, tc.readOnly, rec.Body)
			}

			rec = patchEntityAs(sam, t, app, d, "ticket", "tickets", tc.addr, tc.body, nil)
			if rec.Code != tc.want {
				t.Fatalf("PATCH = %d, want %d (%s)", rec.Code, tc.want, rec.Body)
			}
			if tc.want == http.StatusForbidden && !strings.Contains(rec.Body.String(), "field-affordance:read-only:_content") {
				t.Errorf("403 body = %s, want the _content rule", rec.Body)
			}
		})
	}
}
