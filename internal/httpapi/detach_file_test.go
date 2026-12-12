package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/attachment"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// detachFileCall is a Lua script that calls rela.detach_file with opts and
// returns "OK [removed]" or "ERR message".
func detachFileCall(opts string) string {
	return `local removed, err = rela.detach_file{` + opts + `}
if removed == nil then return { message = "ERR " .. err } end
return { message = "OK [" .. removed .. "]" }`
}

// attachReport stores body on AUD-1's report property as alice.
func (a *attachApp) attachReport(t *testing.T, name, body string) {
	t.Helper()
	msg := a.runAction(t, "alice", attachFileCall(
		`entity = "AUD-1", property = "report", content = "`+body+`", filename = "`+name+`"`))
	if !strings.HasPrefix(msg, "OK ") {
		t.Fatalf("attach %s: %s", name, msg)
	}
}

func TestDetachFile_ActionRemovesTheFile(t *testing.T) {
	a := newAttachApp(t)
	a.attachReport(t, "notes.txt", "plain notes")
	updatesBefore := a.updateRecords()

	if msg := a.runAction(t, "alice", detachFileCall(`entity = "AUD-1", property = "report"`)); msg != "OK [notes.txt]" {
		t.Fatalf("detach = %q, want OK [notes.txt]", msg)
	}
	if n := len(a.stored(t, "report")); n != 0 {
		t.Errorf("%d files left after the detach", n)
	}
	if got := a.updateRecords(); got != updatesBefore+1 {
		t.Errorf("update records for AUD-1: %d after the detach, %d before; want one more", got, updatesBefore)
	}
	// A named file that is not there changes nothing and succeeds.
	msg := a.runAction(t, "alice", detachFileCall(`entity = "AUD-1", property = "report", filename = "notes.txt"`))
	if msg != "OK []" {
		t.Errorf("second detach = %q, want OK []", msg)
	}
	if got := a.updateRecords(); got != updatesBefore+1 {
		t.Errorf("a detach that removed nothing wrote the entity: %d update records", got)
	}
}

// updateRecords counts the audited updates of AUD-1.
func (a *attachApp) updateRecords() int {
	n := 0
	for _, r := range a.audit.Records() {
		if r.Op == audit.OpUpdateEntity && r.Subject != nil && r.Subject.ID == "AUD-1" {
			n++
		}
	}
	return n
}

func TestDescribeDetachFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"no file", fmt.Errorf("%w: property holds 2 files", attachment.ErrNoFileToDetach), "detach_file: no file to detach"},
		{"busy", attachment.ErrBusy, "in progress; retry later"},
		{"acl denial", &acl.ForbiddenError{Decision: acl.Decision{Reason: "no update grant"}},
			`permission denied to update "AUD-1@draft": no update grant`},
		{"field write", &affordances.FieldWriteError{Reason: "locked field"},
			`property "report" of "AUD-1@draft" cannot be changed: locked field`},
		{"validation", &entitymanager.ValidationError{Errors: []*metamodel.ValidationError{
			{Property: "report", Message: "This field is required"}}}, "report: This field is required"},
		{"face gone", fmt.Errorf("get entity: %w", store.ErrNotFound), `"AUD-1@draft" or its file property "report" not found`},
		{"cancelled", fmt.Errorf("lock: %w", context.Canceled), "context canceled"},
		{"internal", errors.New("pq: relation attachments does not exist"), "see the server log"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := describeDetachFailure("AUD-1@draft", "report", tc.err).Error()
			if !strings.Contains(got, tc.want) {
				t.Errorf("message = %q, want it to contain %q", got, tc.want)
			}
			if !strings.HasPrefix(got, "detach_file: ") {
				t.Errorf("message = %q lacks the binding prefix", got)
			}
			if strings.Contains(got, "pq:") {
				t.Errorf("message leaks an internal error: %q", got)
			}
		})
	}
}

func TestDetachFile_Refusals(t *testing.T) {
	for _, tc := range []struct {
		name, user, opts, want string
	}{
		{"no update grant", "dave", `entity = "AUD-1", property = "report"`, "permission denied"},
		{"hidden entity", "mallory", `entity = "AUD-1", property = "report"`,
			`detach_file: entity "AUD-1" or its file property "report" not found`},
		{"missing entity", "alice", `entity = "AUD-9", property = "report"`,
			`entity "AUD-9" or its file property "report" not found`},
		{"not a file property", "alice", `entity = "AUD-1", property = "title"`, `file property "title" not found`},
		{"no file to remove", "alice", `entity = "AUD-1", property = "frozen"`, "no file to detach"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAttachApp(t)
			a.attachReport(t, "notes.txt", "plain notes")
			msg := a.runAction(t, tc.user, detachFileCall(tc.opts))
			if !strings.HasPrefix(msg, "ERR ") || !strings.Contains(msg, tc.want) {
				t.Fatalf("message = %q, want an error containing %q", msg, tc.want)
			}
			if n := len(a.stored(t, "report")); n != 1 {
				t.Errorf("a refused call left %d files, want 1", n)
			}
		})
	}
}

func TestDetachFile_DenialIsAudited(t *testing.T) {
	a := newAttachApp(t)
	a.attachReport(t, "notes.txt", "plain notes")
	a.runAction(t, "dave", detachFileCall(`entity = "AUD-1", property = "report"`))
	for _, r := range a.audit.Records() {
		if r.Op == audit.OpDeniedWrite && r.Subject != nil && r.Subject.ID == "AUD-1" {
			return
		}
	}
	t.Fatalf("no denied-write record: %+v", a.audit.Records())
}

// Schedules, flow steps and background automations call the detacher
// outside an HTTP request, with a bound identity but no read gate.
func TestDetachFile_OutsideRequestIsGated(t *testing.T) {
	a := newAttachApp(t)
	a.attachReport(t, "notes.txt", "plain notes")
	fd, err := newFileDetacher(a.app)
	if err != nil {
		t.Fatal(err)
	}
	req := lua.DetachFileRequest{Entity: "AUD-1", Property: "report"}

	if _, err := fd.DetachFile(boundCtx(t, a, "dave"), req); err == nil ||
		!strings.Contains(err.Error(), "permission denied") {

		t.Errorf("dave outside a request: err = %v, want permission denied", err)
	}
	// No identity bound at all: refused, never written as anyone.
	if _, err := fd.DetachFile(principalCtx("alice"), req); err == nil ||
		!strings.Contains(err.Error(), "no identity") {

		t.Errorf("unbound ctx: err = %v, want a refusal", err)
	}
	if n := len(a.stored(t, "report")); n != 1 {
		t.Fatalf("a refused call left %d files, want 1", n)
	}
	removed, err := fd.DetachFile(boundCtx(t, a, "alice"), req)
	if err != nil || removed != "notes.txt" {
		t.Fatalf("alice: removed %q err %v", removed, err)
	}
}

// TestDetachFile_OtherFaceKeepsSharedBytes: removing a file from the draft
// face drops only draft's reference when published shares the bytes.
func TestDetachFile_OtherFaceKeepsSharedBytes(t *testing.T) {
	app, d := facedAttachmentApp(t, faceEditors(t, "bob"))
	bob := principalCtx("bob")
	if rec := putAttachmentAs(bob, t, app, d, "TKT-1@draft", "screenshot", "a.txt", []byte("shared")); rec.Code != http.StatusOK {
		t.Fatalf("upload = %d (%s)", rec.Code, rec.Body)
	}
	if _, err := app.attachmentOwner.StampAttachments(bob, entity.Ref{ID: "TKT-1", Face: "published"},
		"screenshot", rawScreenshot(t, app, "draft")); err != nil {
		t.Fatalf("stamp published: %v", err)
	}
	fd, err := newFileDetacher(app)
	if err != nil {
		t.Fatal(err)
	}
	ctx := boundCtxFor(bob, t, d)

	if _, err := fd.DetachFile(ctx, lua.DetachFileRequest{Entity: "TKT-1", Property: "screenshot"}); err == nil {
		t.Error("a bare id of a faced entity was accepted")
	}
	removed, err := fd.DetachFile(ctx, lua.DetachFileRequest{Entity: "TKT-1@draft", Property: "screenshot"})
	if err != nil || removed != "a.txt" {
		t.Fatalf("detach on draft: removed %q err %v", removed, err)
	}
	if got := storedContents(t, app); !slices.Equal(got, []string{"shared"}) {
		t.Fatalf("stored bytes %v, want [shared]", got)
	}
	if rec := downloadAs(bob, t, app, d, "TKT-1@published", "a.txt"); rec.Code != http.StatusOK {
		t.Errorf("published download after the draft detach = %d", rec.Code)
	}
	if rec := downloadAs(bob, t, app, d, "TKT-1@draft", "a.txt"); rec.Code != http.StatusNotFound {
		t.Errorf("draft still serves a detached file: %d", rec.Code)
	}
}

func TestNewFileDetacher_RejectsMissingCollaborators(t *testing.T) {
	if _, err := newFileDetacher(nil); err == nil {
		t.Error("nil app accepted")
	}
	if _, err := newFileDetacher(&App{}); err == nil {
		t.Error("app without an attachment handler accepted")
	}
}

// TestDetachFile_FieldGates pins the property gates of the shared preflight
// on the script path: a hidden file property answers like an absent one, and
// a property the principal may not change is refused and audited.
func TestDetachFile_FieldGates(t *testing.T) {
	for _, tc := range []struct {
		name    string
		verdict FieldVerdicts
		want    string
	}{
		{"hidden property", FieldVerdicts{Visible: map[string]bool{"report": false}},
			`detach_file: entity "AUD-1" or its file property "report" not found`},
		{"property not writable", FieldVerdicts{Writable: map[string]bool{"report": false}}, "cannot be changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAttachApp(t)
			a.attachReport(t, "notes.txt", "plain notes")
			setTestResolver(t, a.app, fakeResolver{fv: tc.verdict})
			msg := a.runAction(t, "alice", detachFileCall(`entity = "AUD-1", property = "report"`))
			if !strings.HasPrefix(msg, "ERR ") || !strings.Contains(msg, tc.want) {
				t.Fatalf("message = %q, want an error containing %q", msg, tc.want)
			}
			if n := len(a.stored(t, "report")); n != 1 {
				t.Errorf("a refused call left %d files, want 1", n)
			}
		})
	}
}

// TestDetachFile_BypassDoesNotWiden pins that rela.bypass_acl does not lift
// detach_file past the caller's own grants: dave may not update audits.
func TestDetachFile_BypassDoesNotWiden(t *testing.T) {
	a := newAttachApp(t)
	a.attachReport(t, "notes.txt", "plain notes")
	elevated := dataentryconfig.Action{
		AllowACLBypass:  metamodel.ACLBypassWrite,
		ElevatedUpdates: map[string][]string{"audit": {"title"}},
	}
	msg := a.runActionAs(t, "dave", elevated, `local removed, err = rela.bypass_acl(function(admin)
	return rela.detach_file{entity = "AUD-1", property = "report"}
end)
if removed == nil then return { message = "ERR " .. tostring(err) } end
return { message = "OK " .. removed }`)
	if !strings.HasPrefix(msg, "ERR ") || !strings.Contains(msg, "permission denied") {
		t.Fatalf("message = %q, want a permission denial", msg)
	}
	if n := len(a.stored(t, "report")); n != 1 {
		t.Errorf("an elevated call by a user without the grant left %d files, want 1", n)
	}
}
