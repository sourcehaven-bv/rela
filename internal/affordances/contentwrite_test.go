package affordances_test

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// contentPolicy: `signer` may change only the signature on an adopted
// document, `editor` the signature and the body, and `free` everything (no
// block).
const contentPolicy = `
roles:
  signer:
    read: [document]
    update: ["document@concept", "document@vastgesteld"]
    fields:
      document@vastgesteld:
        - field: ondertekend
  editor:
    read: [document]
    update: ["document@vastgesteld"]
    fields:
      document@vastgesteld:
        - field: ondertekend
        - field: _content
  free:
    read: [document]
    update: ["document@vastgesteld"]
assignments:
  sam: signer
  max: editor
  cho: free
`

// TestCheckContentWrite pins the body as [acl.ContentField] in a `fields:`
// block (TKT-263EZCV): a block that applies to the row and does not name it
// makes the body read-only on an update, roles combine by union, and a
// create never judges the body.
func TestCheckContentWrite(t *testing.T) {
	t.Parallel()
	resolver, decl, err := newFaceBlockResolver(t, contentPolicy)
	if err != nil {
		t.Fatalf("affordances.New: %v", err)
	}
	tests := []struct {
		name     string
		user     string
		face     entity.Face
		create   bool
		readOnly bool
	}{
		{name: "face block without the body", user: "sam", face: "vastgesteld", readOnly: true},
		{name: "face block leaves another face open", user: "sam", face: "concept"},
		{name: "face block naming the body", user: "max", face: "vastgesteld"},
		{name: "no block", user: "cho", face: "vastgesteld"},
		{name: "create is not judged", user: "sam", face: "vastgesteld", create: true},
		{name: "no identity", user: "", face: "vastgesteld", readOnly: true},
		{name: "no identity on create", user: "", face: "vastgesteld", create: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			row := faceBlockDocument(tc.face)
			ctx := t.Context()
			if tc.user != "" {
				ctx = userCtx(t, decl, tc.user)
			}
			verdicts := resolver.FieldVerdicts
			if tc.create {
				verdicts = resolver.CreateFieldVerdicts
			}
			d := affordances.CheckContentWrite(verdicts(ctx, row))
			if (d != nil) != tc.readOnly {
				t.Fatalf("CheckContentWrite = %v, want read-only %v", d, tc.readOnly)
			}
			if d != nil && d.RuleID() != "field-affordance:read-only:_content" {
				t.Errorf("RuleID = %q", d.RuleID())
			}
		})
	}
}

// TestCheckContentWrite_When pins a `when:` on the body grant: it is
// judged on the row like a property grant.
func TestCheckContentWrite_When(t *testing.T) {
	t.Parallel()
	const policy = `
roles:
  gated:
    read: [document]
    update: ["document@vastgesteld"]
    fields:
      document:
        - field: _content
          when: "entity.status == 'open'"
assignments:
  gus: gated
`
	resolver, decl, err := newFaceBlockResolver(t, policy)
	if err != nil {
		t.Fatalf("affordances.New: %v", err)
	}
	for status, readOnly := range map[string]bool{"open": false, "gesloten": true} {
		row := faceBlockDocument("vastgesteld")
		row.Properties = map[string]any{"status": status}
		d := affordances.CheckContentWrite(resolver.FieldVerdicts(userCtx(t, decl, "gus"), row))
		if (d != nil) != readOnly {
			t.Errorf("status %s: CheckContentWrite = %v, want read-only %v", status, d, readOnly)
		}
	}
}

// TestCheckFieldWrite_ContentIsNotAProperty pins that a property named like
// the body is still refused as undeclared, also when the body is writable.
func TestCheckFieldWrite_ContentIsNotAProperty(t *testing.T) {
	t.Parallel()
	resolver, decl, err := newFaceBlockResolver(t, contentPolicy)
	if err != nil {
		t.Fatalf("affordances.New: %v", err)
	}
	for _, user := range []string{"max", "cho"} {
		row := faceBlockDocument("vastgesteld")
		v := resolver.FieldVerdicts(userCtx(t, decl, user), row)
		declared := affordances.DeclaredProperties(faceBlockMeta(), "document")
		d := affordances.CheckFieldWrite(v, declared, map[string]any{acl.ContentField: "x"}, nil)
		if d == nil || d.Rule != affordances.RuleFieldHidden {
			t.Errorf("%s: property %q: got %v, want hidden", user, acl.ContentField, d)
		}
	}
}

// TestNew_ContentFieldOnlyInFields pins that only a `fields:` block may name
// the body.
func TestNew_ContentFieldOnlyInFields(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, block, want string
	}{
		{name: "visible", block: "visible:\n      document:\n        - field: _content",
			want: "only a fields: block may grant"},
		{name: "options", block: "options:\n      document:\n        - field: _content\n          option: x",
			want: `unknown field "_content"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			policy := "roles:\n  r:\n    read: [document]\n    " + tc.block + "\n"
			_, _, err := newFaceBlockResolver(t, policy)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// TestCheckContentWrite_Union pins the role union: a block-less role that
// may update the face opens the body that another role's block closes.
func TestCheckContentWrite_Union(t *testing.T) {
	t.Parallel()
	const policy = `
roles:
  everyone:
    read: [document]
    update: ["document@vastgesteld"]
  signer:
    read: [document]
    update: ["document@vastgesteld"]
    fields:
      document@vastgesteld:
        - field: ondertekend
assignments:
  sam: signer
`
	resolver, decl, err := newFaceBlockResolver(t, policy)
	if err != nil {
		t.Fatalf("affordances.New: %v", err)
	}
	v := resolver.FieldVerdicts(userCtx(t, decl, "sam"), faceBlockDocument("vastgesteld"))
	if d := affordances.CheckContentWrite(v); d != nil {
		t.Errorf("CheckContentWrite = %v, want the body writable", d)
	}
}
