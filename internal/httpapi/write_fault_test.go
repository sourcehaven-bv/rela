package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/git"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// pqFault is the text of a backend fault that must never reach a client.
const pqFault = `pq: relation "tenant_42.entities" does not exist (SQLSTATE 42P01)`

// assertHidden500 fails unless rec is a 500 with the generic detail and
// none of the fault's text.
func assertHidden500(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	body := rec.Body.String()
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body %s", rec.Code, body)
	}
	if strings.Contains(body, "tenant_42") || strings.Contains(body, "SQLSTATE") {
		t.Errorf("body leaks the fault: %s", body)
	}
	if !strings.Contains(body, internalErrorDetail) {
		t.Errorf("body = %s, want the generic detail", body)
	}
}

// TestCatchAllWriters_FaultIs500 pins BUG-E3V44J at each writer that used
// to answer any error as a 422 with its text: a backend fault is a 500
// whose body names nothing of the cause.
func TestCatchAllWriters_FaultIs500(t *testing.T) {
	app := newTestAppV1(t)
	fault := fmt.Errorf("entitymanager: unique check for TKT-1: %w", errors.New(pqFault))
	writers := map[string]func(http.ResponseWriter, *http.Request, error){
		"writeWriteRefused": writeWriteRefused,
		"writePatchError":   writePatchError,
		"writeCreateError":  writeCreateError,
		"writeRelationsValidationError": func(w http.ResponseWriter, r *http.Request, err error) {
			app.write.writeRelationsValidationError(w, r, err)
		},
		"writeAttachmentWriteError": func(w http.ResponseWriter, r *http.Request, err error) {
			writeAttachmentWriteError(w, r, 1<<20, err)
		},
		"writeAttachmentEntityError": func(w http.ResponseWriter, r *http.Request, err error) {
			writeAttachmentEntityError(w, r, "attachment_delete_failed", "Deleting the attachment failed", err)
		},
		"writeRestoreWriteError": writeRestoreWriteError,
		"writeViewError": func(w http.ResponseWriter, r *http.Request, err error) {
			writeViewError(w, r, nil, "TKT-1", err, func() { t.Error("absent called") })
		},
		"failPatch": func(w http.ResponseWriter, r *http.Request, err error) {
			failPatch(err).writeHTTP(w, r)
		},
	}
	for name, write := range writers {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			write(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/tickets/TKT-1", http.NoBody), fault)
			assertHidden500(t, rec)
		})
	}
	if f := failPatch(fault); f.status != http.StatusInternalServerError || strings.Contains(f.detail, "tenant_42") {
		t.Errorf("failPatch = %d %q, want a 500 with no cause", f.status, f.detail)
	}
}

// TestWriteWriteRefused_RefusalsStay422 pins the other side: every client
// refusal the write path raises keeps its 422 and its text.
func TestWriteWriteRefused_RefusalsStay422(t *testing.T) {
	refusals := map[string]error{
		"validation": &entitymanager.ValidationError{Errors: []*metamodel.ValidationError{
			{Type: metamodel.ValidationErrorRequired, Property: "title", Message: "title is required"},
		}},
		"unique":            store.UniquePropertyError{Property: "code"},
		"invalid text":      fmt.Errorf("write entity: %w", &store.InvalidTextError{Where: `property "title"`, Problem: "contains NUL"}),
		"cardinality":       &entitymanager.CardinalityError{},
		"computed":          &entitymanager.ComputedWriteError{EntityType: "ticket", Properties: []string{"total"}},
		"type immutable":    fmt.Errorf("upsert: %w", entitymanager.ErrTypeImmutable),
		"face immutable":    fmt.Errorf("upsert: %w", entitymanager.ErrFaceImmutable),
		"row op":            fmt.Errorf("%w: key %q is already in use", entitymanager.ErrRowOp, "r1"),
		"illegal move":      fmt.Errorf("status: %w", transitions.ErrIllegalTransition),
		"illegal entry":     fmt.Errorf("status: %w", transitions.ErrIllegalEntry),
		"guard denied":      &transitions.GuardError{Prop: "status", From: "a", To: "b", Permission: "approve"},
		"already exists":    fmt.Errorf("%w: TKT-1", entitymanager.ErrEntityAlreadyExists),
		"missing target":    fmt.Errorf("target %w: FEAT-9", entitymanager.ErrEntityNotFound),
		"custom id":         entitymanager.ErrCustomIDNotAllowed,
		"owning rule":       fmt.Errorf("%w: one owner", entitymanager.ErrOwningRule),
		"relation trigger":  fmt.Errorf("%w: blocked", entitymanager.ErrRelationTriggerCheck),
		"abstract type":     &metamodel.AbstractTypeError{Name: "item", Variants: []string{"ticket"}},
		"kept after create": &entitymanager.KeptEntityError{Entity: entity.New("TKT-1", "ticket"), Err: entitymanager.ErrOwningRule},
	}
	for name, err := range refusals {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeWriteRefused(rec, httptest.NewRequest(http.MethodPost, "/api/v1/tickets", http.NoBody), err)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422; body %s", rec.Code, rec.Body.String())
			}
		})
	}
}

// faultyWrites fails every entity and relation write with [pqFault] once
// fail is set, inside a transaction too. Reads pass through.
type faultyWrites struct {
	store.Store
	fail *bool
}

func (f faultyWrites) err() error {
	if *f.fail {
		return errors.New(pqFault)
	}
	return nil
}

func (f faultyWrites) CreateEntity(ctx context.Context, e *entity.Entity) error {
	if err := f.err(); err != nil {
		return err
	}
	return f.Store.CreateEntity(ctx, e)
}

func (f faultyWrites) UpdateEntityIf(
	ctx context.Context, e *entity.Entity, cond store.UpdateCondition,
) (store.EntityVersion, error) {
	if err := f.err(); err != nil {
		return "", err
	}
	return f.Store.UpdateEntityIf(ctx, e, cond)
}

func (f faultyWrites) CreateRelation(
	ctx context.Context, k entity.RelationKey, data *store.RelationData,
) (*entity.Relation, error) {
	if err := f.err(); err != nil {
		return nil, err
	}
	return f.Store.CreateRelation(ctx, k, data)
}

func (f faultyWrites) Tx(ctx context.Context, fn func(store.Store) error) error {
	return f.Store.Tx(ctx, func(s store.Store) error { return fn(faultyWrites{Store: s, fail: f.fail}) })
}

// TestHandlers_StoreWriteFaultIs500 drives the create, PATCH and relation
// create handlers over a store whose writes fail with a database error.
// Each answers 500 and keeps the error text in the server log.
func TestHandlers_StoreWriteFaultIs500(t *testing.T) {
	fail := new(bool)
	f := newFixture()
	f.AddNode(&entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "One"}})
	f.AddNode(&entity.Entity{ID: "TKT-002", Type: "ticket", Properties: map[string]any{"title": "Two"}})
	app := newAppFromParts(nil, testMeta(), f,
		appbuildtest.WithStore(faultyWrites{Store: memstore.New(), fail: fail}))
	*fail = true

	t.Run("create", func(t *testing.T) {
		rec := httptest.NewRecorder()
		app.write.handleV1CreateEntity(rec, httptest.NewRequest(http.MethodPost, "/api/v1/tickets",
			strings.NewReader(`{"properties":{"title":"New"}}`)), "ticket", "tickets")
		assertHidden500(t, rec)
	})
	t.Run("patch", func(t *testing.T) {
		rec := httptest.NewRecorder()
		app.write.handleV1UpdateEntity(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/tickets/TKT-001",
			strings.NewReader(`{"properties":{"title":"Changed"}}`)), "ticket", "tickets", "TKT-001")
		assertHidden500(t, rec)
	})
	t.Run("create relation", func(t *testing.T) {
		rec := httptest.NewRecorder()
		app.write.handleV1CreateRelation(rec, httptest.NewRequest(http.MethodPost,
			"/api/v1/tickets/TKT-001/_relations/depends_on", strings.NewReader(`{"id":"TKT-002"}`)),
			"ticket", "TKT-001", "depends_on")
		assertHidden500(t, rec)
	})
}

// TestGitSyncErrorText pins that a failed sync names a merge conflict and
// nothing else of the go-git error.
func TestGitSyncErrorText(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/_git/sync", http.NoBody)
	remote := errors.New("fetch: repository not found: https://git.internal.example/tenant_42.git")
	got := gitSyncErrorText(r, remote, nil)
	if strings.Contains(got, "tenant_42") || !strings.Contains(got, internalErrorDetail) {
		t.Errorf("remote fault = %q, want the generic text", got)
	}
	got = gitSyncErrorText(r, remote, &git.Status{Conflict: true})
	if strings.Contains(got, "tenant_42") || !strings.Contains(got, "merge conflict") {
		t.Errorf("merge conflict = %q, want it named without the cause", got)
	}
	if got := gitSyncErrorText(r, git.ErrConflictInProgress, nil); got != git.ErrConflictInProgress.Error() {
		t.Errorf("conflict in progress = %q", got)
	}
}

func (f faultyWrites) UpdateRelation(
	ctx context.Context, k entity.RelationKey, data store.RelationData,
) (*entity.Relation, error) {
	if err := f.err(); err != nil {
		return nil, err
	}
	return f.Store.UpdateRelation(ctx, k, data)
}

func (f faultyWrites) DeleteRelation(ctx context.Context, k entity.RelationKey) error {
	if err := f.err(); err != nil {
		return err
	}
	return f.Store.DeleteRelation(ctx, k)
}

// TestRelationEdit_StoreFaultIs500 pins the relation PATCH and DELETE: a
// store fault is a 500 with no cause, not a 404 that quotes it, and a
// missing edge is the 404 with no detail.
func TestRelationEdit_StoreFaultIs500(t *testing.T) {
	fail := new(bool)
	f := newFixture()
	f.AddNode(&entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "One"}})
	f.AddNode(&entity.Entity{ID: "TKT-002", Type: "ticket", Properties: map[string]any{"title": "Two"}})
	f.AddEdge(&entity.Relation{From: "TKT-001", Type: "depends_on", To: "TKT-002"})
	app := newAppFromParts(nil, testMeta(), f,
		appbuildtest.WithStore(faultyWrites{Store: memstore.New(), fail: fail}))
	path := "/api/v1/tickets/TKT-001/_relations/depends_on/TKT-002"

	*fail = true
	rec := httptest.NewRecorder()
	app.write.handleV1UpdateRelation(rec, httptest.NewRequest(http.MethodPatch, path,
		strings.NewReader(`{"meta":{"note":"x"}}`)), "ticket", "TKT-001", "depends_on", "TKT-002")
	assertHidden500(t, rec)

	rec = httptest.NewRecorder()
	app.write.handleV1DeleteRelation(rec, httptest.NewRequest(http.MethodDelete, path, http.NoBody),
		"ticket", "TKT-001", "depends_on", "TKT-002")
	assertHidden500(t, rec)

	rec = httptest.NewRecorder()
	writeRelationEditError(rec, httptest.NewRequest(http.MethodDelete, path, http.NoBody),
		fmt.Errorf("delete relation: %w", store.ErrNotFound))
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "delete relation") {
		t.Errorf("missing edge = %d %s, want a 404 without detail", rec.Code, rec.Body.String())
	}
}

// TestWrite_InvalidTextIs422 pins that text no store can hold is a refusal
// that names the property, on a create and on a PATCH, and stores nothing.
func TestWrite_InvalidTextIs422(t *testing.T) {
	f := newFixture()
	f.AddNode(&entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "One"}})
	app := newAppFromParts(nil, testMeta(), f)
	const body = `{"properties":{"title":"a\u0000b"}}`

	assert422 := func(rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "contains NUL") {
			t.Errorf("status = %d, body %s; want 422 naming the NUL", rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	app.write.handleV1CreateEntity(rec, httptest.NewRequest(http.MethodPost, "/api/v1/tickets",
		strings.NewReader(body)), "ticket", "tickets")
	assert422(rec)

	rec = httptest.NewRecorder()
	app.write.handleV1UpdateEntity(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/tickets/TKT-001",
		strings.NewReader(body)), "ticket", "tickets", "TKT-001")
	assert422(rec)

	got, err := app.store.GetEntity(context.Background(), entity.Ref{ID: "TKT-001"})
	if err != nil || got.Properties["title"] != "One" {
		t.Errorf("stored = %v, %v; want the old title", got, err)
	}
}

// TestWrite_InvalidRelationTextIs422 pins the same refusal for the meta of a
// relation sent with an entity write. The entity is saved before its
// relations, so the title says so.
func TestWrite_InvalidRelationTextIs422(t *testing.T) {
	f := newFixture()
	f.AddNode(&entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "One"}})
	f.AddNode(&entity.Entity{ID: "TKT-002", Type: "ticket", Properties: map[string]any{"title": "Two"}})
	app := newAppFromParts(nil, testMeta(), f)
	rec := httptest.NewRecorder()
	app.write.handleV1UpdateEntity(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/tickets/TKT-001",
		strings.NewReader(`{"relations":{"depends_on":{"data":[{"id":"TKT-002","type":"ticket","meta":{"note":"a\u0000b"}}]}}}`)),
		"ticket", "tickets", "TKT-001")
	body := rec.Body.String()
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "contains NUL") ||
		!strings.Contains(body, "may have been saved") {

		t.Errorf("status = %d, body %s; want 422 naming the NUL", rec.Code, body)
	}
}

// TestWriteFlowError_InvalidTextIs422 pins the refusal for a flow request.
func TestWriteFlowError_InvalidTextIs422(t *testing.T) {
	rec := httptest.NewRecorder()
	writeFlowError(rec, httptest.NewRequest(http.MethodPost, "/", http.NoBody),
		fmt.Errorf("write entity: %w", &store.InvalidTextError{Where: `property "title"`, Problem: "contains NUL"}))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "contains NUL") {
		t.Errorf("status = %d, body %s; want 422 naming the NUL", rec.Code, rec.Body.String())
	}
}

// TestCreate_ManualIDRefusalsAre422 drives real manager refusals of a
// manual id through the create and dry-run handlers: each is a 422 that
// keeps the manager's message.
func TestCreate_ManualIDRefusalsAre422(t *testing.T) {
	meta := testMeta()
	meta.Entities["tag"] = metamodel.EntityDef{
		Label: "Tag", IDType: "manual", IDPrefix: "TAG-",
		Properties: map[string]metamodel.PropertyDef{"name": {Type: "string"}},
	}
	app := newAppFromParts(nil, meta, newFixture())
	cases := []struct {
		name, body, want string
		dryRun           bool
	}{
		{"bad manual id", `{"id":"TAG-a b","properties":{"name":"x"}}`, "invalid characters", false},
		{"consecutive dashes", `{"id":"TAG--a","properties":{"name":"x"}}`, "consecutive dashes", false},
		{"missing manual id", `{"properties":{"name":"x"}}`, "manual", false},
		{"dry run with a bad id", `{"id":"TAG-a b","properties":{"name":"x"}}`, "invalid characters", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/tags", strings.NewReader(tc.body))
			if tc.dryRun {
				app.write.handleV1DryRunCreate(rec, req, "tag", "tags")
			} else {
				app.write.handleV1CreateEntity(rec, req, "tag", "tags")
			}
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), tc.want) {
				t.Errorf("status = %d, body %s; want 422 naming %q", rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
}
