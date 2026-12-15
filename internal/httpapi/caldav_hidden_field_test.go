package httpapi

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// BUG-AYE6M99: what a CalDAV write answers may depend on the request and on
// the to-do as the caller can read it, never on a value `visible:` hides.

const caldavCompletedAt = "2026-10-12T09:00:00Z"

// caldavAppHiding serves one task holding props, with every property mapped,
// to alice, whose role may update it and sees every property except hidden.
func caldavAppHiding(t *testing.T, props map[string]any, hidden ...string) *App {
	t.Helper()
	app := caldavTestApp(t, &entity.Entity{ID: readableTaskID, Type: "task", Properties: maps.Clone(props)})
	def := app.State().Meta.Entities["task"]
	def.Properties["priority"] = metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger}
	def.Properties["completed_at"] = metamodel.PropertyDef{Type: metamodel.PropertyTypeDatetime}

	tasks := app.State().Cfg.CalDAV.Static["tasks"]
	tasks.Where = nil
	tasks.Description = "notes"
	tasks.Priority = "priority"
	completion := *tasks.Completion
	completion.CompletedAt = "completed_at"
	tasks.Completion = &completion
	app.State().Cfg.CalDAV.Static["tasks"] = tasks

	var visible []acl.FieldGrant
	for name := range def.Properties {
		if !slices.Contains(hidden, name) {
			visible = append(visible, acl.FieldGrant{Field: name})
		}
	}
	all := []string{"task"}
	bindCalDAVRole(t, app, acl.RoleDef{
		Read: all, Update: all, Visible: map[string][]acl.FieldGrant{"task": visible},
	})
	seedCalDAVAlias(t, app, "MINE", readableTaskID)
	return app
}

func caldavVTODO(lines ...string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTODO\r\nUID:MINE\r\nDTSTAMP:20261012T080000Z\r\n" +
		strings.Join(lines, "\r\n") + "\r\nEND:VTODO\r\nEND:VCALENDAR\r\n"
}

func storedTaskProps(t *testing.T, app *App) map[string]any {
	t.Helper()
	e, err := app.store.GetEntity(t.Context(), entity.Ref{ID: readableTaskID})
	if err != nil {
		t.Fatalf("GetEntity: %v", err)
	}
	return e.Properties
}

func withProp(props map[string]any, name string, value any) map[string]any {
	out := maps.Clone(props)
	delete(out, name)
	if value != nil {
		out[name] = value
	}
	return out
}

// TestCalDAV_HiddenValueIsNotGuessable sends one request against rows that
// differ only in a hidden property. The answer, and what the write did to the
// visible properties, must be the same for each.
func TestCalDAV_HiddenValueIsNotGuessable(t *testing.T) {
	base := map[string]any{"title": "Mine", "status": "todo"}
	done := map[string]any{"title": "Mine", "status": "done", "due": "2026-10-20"}
	tests := []struct {
		name    string
		hidden  string
		row     map[string]any
		stored  []any
		send    []string
		refused bool
	}{
		{"guessed text", "notes", base, []any{"guess", "other", nil},
			[]string{"SUMMARY:Edited", "STATUS:NEEDS-ACTION", "DESCRIPTION:guess"}, true},
		{"guessed empty text", "notes", base, []any{"", "other", nil},
			[]string{"SUMMARY:Edited", "STATUS:NEEDS-ACTION", "DESCRIPTION:"}, false},
		{"guessed due date", "due", base, []any{"2026-10-20", "2026-10-21", nil},
			[]string{"SUMMARY:Edited", "STATUS:NEEDS-ACTION", "DUE;VALUE=DATE:20261020"}, true},
		{"guessed priority", "priority", base, []any{3, 5, nil},
			[]string{"SUMMARY:Edited", "STATUS:NEEDS-ACTION", "PRIORITY:3"}, true},
		{"guessed done status", "status", base, []any{"done", "todo"},
			[]string{"SUMMARY:Edited", "STATUS:COMPLETED"}, true},
		{"served status", "status", base, []any{"done", "todo"},
			[]string{"SUMMARY:Edited", "STATUS:NEEDS-ACTION"}, false},
		{"guessed completion time", "completed_at", done, []any{caldavCompletedAt, "2026-10-13T09:00:00Z", nil},
			[]string{"SUMMARY:Edited", "STATUS:COMPLETED", "COMPLETED:20261012T090000Z"}, false},
		{"completed with a hidden completion time", "completed_at", base, []any{caldavCompletedAt, "2026-10-13T09:00:00Z", nil},
			[]string{"SUMMARY:Edited", "STATUS:COMPLETED", "COMPLETED:20261012T090000Z"}, true},
		{"reopened with a hidden completion time", "completed_at", done, []any{caldavCompletedAt, nil},
			[]string{"SUMMARY:Edited", "STATUS:NEEDS-ACTION"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var first *httptest.ResponseRecorder
			for _, value := range tc.stored {
				row := withProp(tc.row, tc.hidden, value)
				app := caldavAppHiding(t, row, tc.hidden)
				rec := doCalDAV(t, app, http.MethodPut, caldavTaskPath("MINE"), caldavVTODO(tc.send...))

				want := row
				if !tc.refused {
					want = withProp(row, "title", "Edited")
				}
				if got := storedTaskProps(t, app); !reflect.DeepEqual(got, want) {
					t.Errorf("stored %v: row = %v, want %v", value, got, want)
				}
				if rec.Code >= http.StatusBadRequest || (rec.Header().Get("ETag") == "") != tc.refused {
					t.Errorf("stored %v: PUT = %d, ETag %q, want refused = %v\n%s",
						value, rec.Code, rec.Header().Get("ETag"), tc.refused, rec.Body)
				}
				if first == nil {
					first = rec
					continue
				}
				sameBody := rec.Body.String() == first.Body.String()
				sameETag := rec.Header().Get("ETag") == first.Header().Get("ETag")
				if rec.Code != first.Code || !sameBody || !sameETag {
					t.Errorf("stored %v answers differently:\n%d %v %s\n%d %v %s", value,
						rec.Code, rec.Header(), rec.Body, first.Code, first.Header(), first.Body)
				}
			}
		})
	}
}

// TestCalDAV_ServedTodoRoundTripsWithHiddenFields: a client that reads a
// to-do and sends it back, unchanged or with a new title, keeps working
// whichever mapped property is hidden. The row keeps every other value,
// including the visible completion time under a hidden status.
func TestCalDAV_ServedTodoRoundTripsWithHiddenFields(t *testing.T) {
	row := map[string]any{
		"title": "Mine", "status": "done", "due": "2026-10-20", "notes": "private", "priority": 3,
		"completed_at": caldavCompletedAt,
	}
	for _, hidden := range []string{"", "notes", "due", "priority", "status", "completed_at"} {
		t.Run("hidden "+hidden, func(t *testing.T) {
			app := caldavAppHiding(t, row, hidden)
			get := doCalDAV(t, app, http.MethodGet, caldavTaskPath("MINE"), "")
			if get.Code != http.StatusOK {
				t.Fatalf("GET = %d\n%s", get.Code, get.Body)
			}
			served := get.Body.String()
			if hidden == "notes" && strings.Contains(served, "private") {
				t.Fatalf("GET serves the hidden value:\n%s", served)
			}

			put := doCalDAV(t, app, http.MethodPut, caldavTaskPath("MINE"), served)
			if put.Code >= http.StatusBadRequest || put.Header().Get("ETag") != get.Header().Get("ETag") {
				t.Errorf("unchanged PUT = %d, ETag %q, want the served %q",
					put.Code, put.Header().Get("ETag"), get.Header().Get("ETag"))
			}
			if got := storedTaskProps(t, app); !reflect.DeepEqual(got, row) {
				t.Errorf("after an unchanged PUT: row = %v, want %v", got, row)
			}

			put = doCalDAV(t, app, http.MethodPut, caldavTaskPath("MINE"),
				strings.Replace(served, "SUMMARY:Mine", "SUMMARY:Edited", 1))
			if put.Code >= http.StatusBadRequest || put.Header().Get("ETag") == "" {
				t.Errorf("title edit = %d, ETag %q, want it accepted", put.Code, put.Header().Get("ETag"))
			}
			if got, want := storedTaskProps(t, app), withProp(row, "title", "Edited"); !reflect.DeepEqual(got, want) {
				t.Errorf("after a title edit: row = %v, want %v", got, want)
			}
		})
	}
}

// TestCalDAV_ResentInventedCompletionTime: a completed to-do without a
// readable completion time is served with an invented one, which a later
// request does not reproduce. Sending it back still saves the title, and the
// invented time is not stored.
func TestCalDAV_ResentInventedCompletionTime(t *testing.T) {
	row := map[string]any{"title": "Mine", "status": "done"}
	for _, stored := range []any{caldavCompletedAt, nil} {
		for _, hidden := range []string{"", "completed_at"} {
			if stored != nil && hidden == "" {
				continue
			}
			props := withProp(row, "completed_at", stored)
			app := caldavAppHiding(t, props, hidden)
			rec := doCalDAV(t, app, http.MethodPut, caldavTaskPath("MINE"),
				caldavVTODO("SUMMARY:Edited", "STATUS:COMPLETED", "COMPLETED:20261101T101112Z"))
			if rec.Code >= http.StatusBadRequest || rec.Header().Get("ETag") == "" {
				t.Errorf("stored %v, hidden %q: PUT = %d, ETag %q, want it accepted",
					stored, hidden, rec.Code, rec.Header().Get("ETag"))
			}
			if got, want := storedTaskProps(t, app), withProp(props, "title", "Edited"); !reflect.DeepEqual(got, want) {
				t.Errorf("stored %v, hidden %q: row = %v, want %v", stored, hidden, got, want)
			}
		}
	}
}

// TestCalDAV_ChangedPriorityInAnOverlappingBucket: the served priority and the
// new one map to the same value, but the client did change the number, so the
// value it maps to is written.
func TestCalDAV_ChangedPriorityInAnOverlappingBucket(t *testing.T) {
	for send, want := range map[string]string{"PRIORITY:1": "critical", "PRIORITY:2": "high"} {
		app := caldavAppHiding(t, map[string]any{"title": "Mine", "status": "todo", "notes": "high"})
		tasks := app.State().Cfg.CalDAV.Static["tasks"]
		tasks.Priority, tasks.Description = "", ""
		tasks.PriorityMap = &dataentryconfig.CalDAVPriorityMap{
			Property: "notes",
			Buckets: []dataentryconfig.CalDAVPriorityBucket{
				{Value: "critical", From: 1, To: 4, Emit: 1}, {Value: "high", From: 2, To: 4, Emit: 2},
			},
		}
		app.State().Cfg.CalDAV.Static["tasks"] = tasks
		doCalDAV(t, app, http.MethodPut, caldavTaskPath("MINE"),
			caldavVTODO("SUMMARY:Mine", "STATUS:NEEDS-ACTION", send))
		if got := storedTaskProps(t, app)["notes"]; got != want {
			t.Errorf("%s: stored %v, want %q", send, got, want)
		}
	}
}

// TestCalDAV_ResentOpenStatusKeepsAnInProgressStatus: a status the mapping has
// no word for is served as open, and sending that back does not reset it.
func TestCalDAV_ResentOpenStatusKeepsAnInProgressStatus(t *testing.T) {
	app := caldavAppHiding(t, map[string]any{"title": "Mine", "status": "doing"})
	doCalDAV(t, app, http.MethodPut, caldavTaskPath("MINE"), caldavVTODO("SUMMARY:Edited", "STATUS:NEEDS-ACTION"))
	requireTaskState(t, app, readableTaskID, "Edited", "doing")
}

// unreadableRowStore fails every full read of a row.
type unreadableRowStore struct {
	store.Store
}

func (unreadableRowStore) GetEntity(context.Context, entity.Ref) (*entity.Entity, error) {
	return nil, errors.New("disk path /secret is broken")
}

// TestCalDAV_FailedComparisonIsRetryable: when the stored row cannot be read
// for the comparison, a caller who may read it gets the retryable 503 without
// the cause, and a caller who may not gets the 404 of a missing row.
func TestCalDAV_FailedComparisonIsRetryable(t *testing.T) {
	app := caldavAppWithRowPolicy(t)
	app.reader = entityReader{store: unreadableRowStore{app.store}}
	for id, want := range map[string]int{
		readableTaskID: http.StatusServiceUnavailable,
		hiddenTaskID:   http.StatusNotFound,
	} {
		seedCalDAVAlias(t, app, "MINE", id)
		rec := doCalDAV(t, app, http.MethodPut, caldavTaskPath("MINE"),
			caldavVTODO("SUMMARY:Edited", "STATUS:NEEDS-ACTION"))
		if rec.Code != want || strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s: PUT = %d %q, want %d without the cause", id, rec.Code, rec.Body, want)
		}
	}
	requireTaskState(t, app, readableTaskID, "Mine", "todo")
	requireTaskState(t, app, hiddenTaskID, "Secret", "todo")
}

// TestCalDAV_ReopenWithoutCompletionTime: reopening a to-do clears the
// completion time, but when the visible row has none there is nothing to
// clear, so a role that may write only the status can still reopen it.
func TestCalDAV_ReopenWithoutCompletionTime(t *testing.T) {
	app := caldavAppHiding(t, map[string]any{"title": "Mine", "status": "done"})
	all := []string{"task"}
	bindCalDAVRole(t, app, acl.RoleDef{
		Read: all, Update: all, Fields: map[string][]acl.FieldGrant{"task": {{Field: "status"}}},
	})
	rec := doCalDAV(t, app, http.MethodPut, caldavTaskPath("MINE"),
		caldavVTODO("SUMMARY:Mine", "STATUS:NEEDS-ACTION"))
	if rec.Code >= http.StatusBadRequest {
		t.Fatalf("PUT = %d\n%s", rec.Code, rec.Body)
	}
	requireTaskState(t, app, readableTaskID, "Mine", "todo")
}
