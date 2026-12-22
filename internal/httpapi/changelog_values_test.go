package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/visibility"

	"github.com/Sourcehaven-BV/rela/pkg/uihost/viewconfig"
)

// changeLogACL hides priority from viewers on every ticket, and from
// conditional viewers unless the ticket is open; admins see every field, and
// an owner sees every field only through an owns edge.
const changeLogACL = `
roles:
  viewer:
    read: [ticket]
    visible:
      ticket:
        - field: title
        - field: status
  conditional:
    read: [ticket]
    visible:
      ticket:
        - field: title
        - field: status
        - field: priority
          when: "entity.status == 'open'"
  admin:
    read: [ticket]
  owner:
    read: [ticket]
    visible:
      ticket:
        - field: title
        - field: status
        - field: priority
role_relations:
  owns:
    confers: owner
assignments:
  alice: viewer
  carol: conditional
  bob: admin
`

// changeLogApp is a policy app with TKT-001 and a log holding one update of
// its status and priority, with kept values.
func changeLogApp(t *testing.T) *App {
	t.Helper()
	app := buildPolicyApp(t, changeLogACL, nil)
	seedEntity(app, &entity.Entity{ID: "TKT-001", Type: "ticket",
		Properties: map[string]any{"title": "t", "status": "done", "priority": "secret-new"}})
	upd := entityEntry(2, audit.OpUpdateEntity, "ticket", "TKT-001")
	upd.Record.Summary = "updated: priority,status"
	upd.Record.Principal = principal.Principal{User: "dana", Tool: principal.ToolDataEntry}
	log := &fakeAuditLog{
		entries: []audit.Entry{upd, entityEntry(1, audit.OpCreateEntity, "ticket", "TKT-001")},
		values: map[int64][]audit.FieldChange{2: audit.FieldChanges(
			map[string]any{"status": "open", "priority": "secret-old"},
			map[string]any{"status": "done", "priority": "secret-new"},
			[]string{"priority", "status"})},
	}
	if err := SetAuditLog(app, log); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreateRelation(context.Background(),
		entity.RelationKey{From: "dora", Type: "owns", To: "TKT-001"}, nil); err != nil {
		t.Fatal(err)
	}
	return app
}

func changesAs(t *testing.T, app *App, user string) (body changesResponse, raw string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/_changes/ticket/TKT-001", http.NoBody)
	req = req.WithContext(acltest.Bind(principal.With(req.Context(),
		principal.Principal{User: user, Tool: principal.ToolDataEntry}), t, app.acl))
	rec := httptest.NewRecorder()
	handleV1Changes(app, rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: got %d; body=%s", user, rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body, rec.Body.String()
}

// TestChangeLog_HiddenFieldValuesNeverServed is the ACL test of
// TKT-60J7BMC: a field the reader cannot see on every row is neither named
// nor valued in the change log, a visible field shows its old and new
// value, a field seen only through a relation-conferred role is named
// without values, and a reader who sees the field everywhere gets its values.
func TestChangeLog_HiddenFieldValuesNeverServed(t *testing.T) {
	app := changeLogApp(t)

	for _, user := range []string{"alice", "carol"} {
		t.Run(user+" sees status values only", func(t *testing.T) {
			body, raw := changesAs(t, app, user)
			if strings.Contains(raw, "secret-") || strings.Contains(raw, "priority") {
				t.Fatalf("hidden field leaked: %s", raw)
			}
			upd := body.Changes[0]
			want := []visibility.ChangedField{{Name: "status", Values: &visibility.FieldValues{
				Old: json.RawMessage(`"open"`), New: json.RawMessage(`"done"`)}}}
			if !jsonEqual(t, upd.Fields, want) {
				t.Errorf("fields = %+v, want %+v", upd.Fields, want)
			}
		})
	}

	t.Run("relation-conferred reader gets names without values", func(t *testing.T) {
		body, raw := changesAs(t, app, "dora")
		if strings.Contains(raw, "secret-") {
			t.Fatalf("value shown through a relation-conferred role: %s", raw)
		}
		want := []visibility.ChangedField{{Name: "priority"}, {Name: "status"}}
		if !jsonEqual(t, body.Changes[0].Fields, want) {
			t.Errorf("fields = %+v, want %+v", body.Changes[0].Fields, want)
		}
	})

	t.Run("admin sees both", func(t *testing.T) {
		_, raw := changesAs(t, app, "bob")
		if !strings.Contains(raw, `"old":"secret-old"`) || !strings.Contains(raw, `"new":"secret-new"`) {
			t.Errorf("admin should see priority values: %s", raw)
		}
	})
}

// TestChangeLog_Config: the type's change_log block hides a system actor's
// records and turns values off.
func TestChangeLog_Config(t *testing.T) {
	app := changeLogApp(t)
	log := app.auditRead.log.(*fakeAuditLog)
	sys := entityEntry(3, audit.OpUpdateEntity, "ticket", "TKT-001")
	sys.Record.Summary = "updated: status"
	sys.Record.Principal = principal.Principal{User: "system:scheduler", Tool: principal.ToolCLI}
	sys.Record.Time = time.Unix(3, 0).UTC()
	log.entries = append([]audit.Entry{sys}, log.entries...)
	off := false
	app.Cfg().EntityViews = map[string]dataentryconfig.EntityViewConfig{
		"ticket": {ChangeLog: &viewconfig.ChangeLog{HideSystem: true, ShowValues: &off}},
	}

	body, _ := changesAs(t, app, "bob")
	if len(body.Changes) != 2 || body.Changes[0].Seq != 2 {
		t.Fatalf("changes = %+v, want the update and the create", body.Changes)
	}
	if body.Changes[0].Fields != nil {
		t.Errorf("show_values: false still served fields: %+v", body.Changes[0].Fields)
	}
}

func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	ja, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	jb, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(ja, jb)
}

// TestChangeLog_DeclaredNameWithComma: the change log knows the declared
// names of the type, so the entries of one such name are judged as that name.
func TestChangeLog_DeclaredNameWithComma(t *testing.T) {
	app := changeLogApp(t)
	def := app.Meta().Entities["ticket"]
	def.Properties["ref,code"] = metamodel.PropertyDef{Type: "string"}
	upd := entityEntry(2, audit.OpUpdateEntity, "ticket", "TKT-001")
	upd.Record.Summary = "updated: ref,code,status"
	log := &fakeAuditLog{entries: []audit.Entry{upd, entityEntry(1, audit.OpCreateEntity, "ticket", "TKT-001")}}
	if err := SetAuditLog(app, log); err != nil {
		t.Fatal(err)
	}
	body, _ := changesAs(t, app, "alice")
	if len(body.Changes) == 0 || body.Changes[0].Summary != "updated: status" {
		t.Errorf("changes = %+v, want the update with status only", body.Changes)
	}
}
