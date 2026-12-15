package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// caldavAppWithFieldsBlock is caldavTestApp where alice holds a role whose
// `fields:` block for task names only status, and DESCRIPTION maps to the
// body.
func caldavAppWithFieldsBlock(t *testing.T) *App {
	t.Helper()
	mine := task(readableTaskID, "Mine", "todo", "")
	mine.Content = "Adopted text"
	app := caldavTestApp(t, mine)
	tasks := app.State().Cfg.CalDAV.Static["tasks"]
	tasks.Description = dataentryconfig.CalDAVDescriptionBody
	app.State().Cfg.CalDAV.Static["tasks"] = tasks
	all := []string{"task"}
	bindCalDAVRole(t, app, acl.RoleDef{
		Read: all, Update: all,
		Fields: map[string][]acl.FieldGrant{"task": {{Field: "status"}}},
	})
	return app
}

// bindCalDAVRole rewires app so every request is alice, holding only role,
// with one policy behind the read gate, the redactor and the field gate.
func bindCalDAVRole(t *testing.T, app *App, role acl.RoleDef) {
	t.Helper()
	d := mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"signer": role},
		Assignments: map[string]string{hiddenCalDAVUser: "signer"},
	}, app.store)
	meta := app.State().Meta
	svc := appbuildtest.New(meta, appbuildtest.WithStore(app.store),
		appbuildtest.WithFS(app.fs, app.paths), appbuildtest.WithDeclarative(d))
	rebindApp(app, app.fs, app.paths, svc)
	setTestACL(t, app, d)
	resolver, err := affordances.New(meta, storeRelationLookup{st: app.store}, d)
	if err != nil {
		t.Fatalf("affordances.New: %v", err)
	}
	setTestResolver(t, app, &policyResolver{inner: resolver})
	app.SetPrincipalResolver(func(*http.Request) principal.Principal {
		return principal.Principal{User: hiddenCalDAVUser, Tool: principal.ToolDataEntry}
	})
}

func caldavTodo(uid, summary, status, description string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTODO\r\nUID:" + uid +
		"\r\nDTSTAMP:20261012T080000Z\r\nSUMMARY:" + summary +
		"\r\nSTATUS:" + status + "\r\nDESCRIPTION:" + description +
		"\r\nEND:VTODO\r\nEND:VCALENDAR\r\n"
}

// TestCalDAV_FieldsBlockGatesBody pins TKT-263EZCV on CalDAV: a client
// resends the whole to-do, so the unchanged title and body are no change and
// the granted status still saves; a changed description is a body write the
// block does not grant, and the stored body stays.
func TestCalDAV_FieldsBlockGatesBody(t *testing.T) {
	t.Run("whole PUT with only the granted field changed", func(t *testing.T) {
		app := caldavAppWithFieldsBlock(t)
		seedCalDAVAlias(t, app, "MINE", readableTaskID)
		rec := doCalDAV(t, app, http.MethodPut, caldavTaskPath("MINE"),
			caldavTodo("MINE", "Mine", "COMPLETED", "Adopted text"))
		if rec.Code >= 400 {
			t.Fatalf("PUT = %d\n%s", rec.Code, rec.Body)
		}
		requireTaskState(t, app, readableTaskID, "Mine", "done")
	})
	t.Run("changed description is refused", func(t *testing.T) {
		app := caldavAppWithFieldsBlock(t)
		seedCalDAVAlias(t, app, "MINE", readableTaskID)
		doCalDAV(t, app, http.MethodPut, caldavTaskPath("MINE"),
			caldavTodo("MINE", "Mine", "NEEDS-ACTION", "Rewritten text"))
		e, err := app.store.GetEntity(context.Background(), entity.Ref{ID: readableTaskID})
		if err != nil {
			t.Fatalf("GetEntity: %v", err)
		}
		if strings.TrimSpace(e.Content) != "Adopted text" {
			t.Errorf("body = %q, want the stored body kept", e.Content)
		}
	})
}
