package entitymanager_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// fakeSaveHooks upper-cases the title of a requirement and records how it
// was called.
type fakeSaveHooks struct {
	err    error
	calls  atomic.Int32
	inTx   atomic.Bool
	sawOld atomic.Bool
	// during runs on each call, before the hook returns.
	during func()
}

func (h *fakeSaveHooks) Has(typ string) bool { return typ == "requirement" }

func (h *fakeSaveHooks) BeforeSave(
	ctx context.Context, _ string, props, old map[string]any,
) (entitymanager.SaveHookChange, error) {
	h.calls.Add(1)
	if store.InTx(ctx) {
		h.inTx.Store(true)
	}
	if old != nil {
		h.sawOld.Store(true)
	}
	if h.during != nil {
		h.during()
	}
	if h.err != nil {
		return entitymanager.SaveHookChange{}, h.err
	}
	title, _ := props["title"].(string)
	p := entity.Patch{Properties: map[string]any{}}
	if up := strings.ToUpper(title); up != title {
		p.Properties["title"] = up
	}
	return entitymanager.SaveHookChange{Name: "hooks/req.lua", Patch: p}, nil
}

func newHookedManager(t *testing.T, hooks entitymanager.SaveHooks) (*entitymanager.Manager, store.Store, *audit.Memory) {
	t.Helper()
	st := memstore.New()
	sink := audit.NewMemory()
	mgr, err := entitymanager.New(entitymanager.Deps{
		Store:       st,
		Meta:        parseMeta(t),
		Templater:   nopTemplater{},
		Audit:       sink,
		ACL:         acl.NopACL{},
		Transitions: transitions.NoTransitions(),
		FieldGate:   entitymanager.AllowAllFieldGate{},
		AnchorGuard: entitymanager.NopAnchorGuard{},
		TxHooks:     entitymanager.TxHooks{Save: hooks},
	})
	if err != nil {
		t.Fatalf("entitymanager.New: %v", err)
	}
	return mgr, st, sink
}

func createHookedReq(t *testing.T, mgr *entitymanager.Manager, title string) *entity.Entity {
	t.Helper()
	e := entity.New("", "requirement")
	e.SetString("title", title)
	res, err := mgr.CreateEntity(context.Background(), e, entity.CreateOptions{})
	if err != nil {
		t.Fatalf("CreateEntity: %v", err)
	}
	return res.Entity
}

func lastSummary(sink *audit.Memory) string {
	recs := sink.Records()
	if len(recs) == 0 {
		return ""
	}
	return recs[len(recs)-1].Summary
}

func TestSaveHook_CreateAndUpdate(t *testing.T) {
	hooks := &fakeSaveHooks{}
	mgr, st, sink := newHookedManager(t, hooks)
	created := createHookedReq(t, mgr, "first")
	if created.GetString("title") != "FIRST" {
		t.Errorf("create title = %q", created.GetString("title"))
	}
	if got := lastSummary(sink); got != "created; hook:hooks/req.lua: title" {
		t.Errorf("create summary = %q", got)
	}
	if hooks.inTx.Load() {
		t.Error("the create hook ran inside a store transaction")
	}

	res, err := mgr.PatchEntity(context.Background(), created.ID, entity.Patch{
		Properties: map[string]any{"title": "second", "status": "draft"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Entity.GetString("title") != "SECOND" || !hooks.sawOld.Load() {
		t.Errorf("patch title = %q, sawOld = %v", res.Entity.GetString("title"), hooks.sawOld.Load())
	}
	if got := lastSummary(sink); got != "updated: status,title; hook:hooks/req.lua: title" {
		t.Errorf("patch summary = %q", got)
	}

	row, err := st.GetEntity(context.Background(), created.Ref())
	if err != nil {
		t.Fatal(err)
	}
	row.SetString("title", "lower")
	if err = st.UpdateEntity(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	if _, err = mgr.PatchEntity(context.Background(), created.ID, entity.Patch{
		Properties: map[string]any{"status": "open"},
	}); err != nil {
		t.Fatal(err)
	}
	if got := lastSummary(sink); got != "updated: status; hook:hooks/req.lua: title" {
		t.Errorf("hook-only summary = %q", got)
	}

	upd := res.Entity.Clone()
	upd.SetString("title", "third")
	res, err = mgr.UpdateEntity(context.Background(), upd)
	if err != nil {
		t.Fatal(err)
	}
	if res.Entity.GetString("title") != "THIRD" {
		t.Errorf("update title = %q", res.Entity.GetString("title"))
	}
	if hooks.inTx.Load() {
		t.Error("an update hook ran inside a store transaction")
	}
}

func TestSaveHook_BatchAndLinkedRunOutsideTx(t *testing.T) {
	hooks := &fakeSaveHooks{}
	mgr, _, _ := newHookedManager(t, hooks)
	e := entity.New("", "requirement")
	e.SetString("title", "batch")
	res, err := entitymanager.CreateBatch(context.Background(), mgr, entitymanager.Batch{
		Entities: []entitymanager.BatchEntity{{Entity: e}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Entities[0].Entity.GetString("title") != "BATCH" {
		t.Errorf("batch title = %q", res.Entities[0].Entity.GetString("title"))
	}
	l := entity.New("", "requirement")
	l.SetString("title", "linked")
	lres, err := entitymanager.CreateLinked(context.Background(), mgr, entitymanager.LinkedCreate{Entity: l})
	if err != nil {
		t.Fatal(err)
	}
	if lres.Create.Entity.GetString("title") != "LINKED" {
		t.Errorf("linked title = %q", lres.Create.Entity.GetString("title"))
	}
	if hooks.inTx.Load() {
		t.Error("a batch or linked hook ran inside a store transaction")
	}
}

func TestSaveHook_Errors(t *testing.T) {
	refusal := &metamodel.ValidationError{Type: metamodel.ValidationErrorHook, Message: "no"}
	t.Run("refusal is a validation error", func(t *testing.T) {
		mgr, _, _ := newHookedManager(t, &fakeSaveHooks{err: refusal})
		e := entity.New("", "requirement")
		e.SetString("title", "x")
		_, err := mgr.CreateEntity(context.Background(), e, entity.CreateOptions{})
		var verr *entitymanager.ValidationError
		if !errors.As(err, &verr) || verr.Errors[0].Type != metamodel.ValidationErrorHook {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("runtime error is ErrHookFailed", func(t *testing.T) {
		mgr, _, _ := newHookedManager(t, &fakeSaveHooks{err: errors.New("lua: nil index at line 3")})
		e := entity.New("", "requirement")
		e.SetString("title", "x")
		_, err := mgr.CreateEntity(context.Background(), e, entity.CreateOptions{})
		if !errors.Is(err, entitymanager.ErrHookFailed) || strings.Contains(err.Error(), "line 3") {
			t.Errorf("err = %v", err)
		}
	})
}

// TestSaveHook_ConflictRerunsOnce pins the compare-and-swap of a hooked
// write: a row changed while the hook ran makes the hook run once more on
// the newer row, and a second loss is returned as a conflict.
func TestSaveHook_ConflictRerunsOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		title     string
		interfere int32
		wantCalls int32
		wantErr   bool
	}{
		"one rerun":     {title: "b", interfere: 1, wantCalls: 2},
		"two conflicts": {title: "b", interfere: 2, wantCalls: 2, wantErr: true},
		"no-op hook":    {title: "B", interfere: 2, wantCalls: 3},
	} {
		t.Run(name, func(t *testing.T) {
			hooks := &fakeSaveHooks{}
			mgr, st, _ := newHookedManager(t, hooks)
			created := createHookedReq(t, mgr, "a")
			hooks.calls.Store(0)
			hooks.during = func() {
				if hooks.calls.Load() > tc.interfere {
					return
				}
				row, err := st.GetEntity(context.Background(), created.Ref())
				if err != nil {
					t.Error(err)
					return
				}
				row.SetString("status", fmt.Sprintf("bumped-%d", hooks.calls.Load()))
				if err := st.UpdateEntity(context.Background(), row); err != nil {
					t.Error(err)
				}
			}
			_, err := mgr.PatchEntity(context.Background(), created.ID, entity.Patch{
				Properties: map[string]any{"title": tc.title},
			})
			var conflict *store.VersionConflictError
			if gotErr := errors.As(err, &conflict); gotErr != tc.wantErr {
				t.Errorf("err = %v, want conflict %v", err, tc.wantErr)
			}
			if got := hooks.calls.Load(); got != tc.wantCalls {
				t.Errorf("hook ran %d times, want %d", got, tc.wantCalls)
			}
		})
	}
}

// TestSaveHook_BodyChangeSummary: the body change is named between the
// caller's properties and the hook's.
func TestSaveHook_BodyChangeSummary(t *testing.T) {
	mgr, _, sink := newHookedManager(t, &fakeSaveHooks{})
	created := createHookedReq(t, mgr, "first")
	body := "new text"
	for _, tc := range []struct {
		props map[string]any
		want  string
	}{
		{map[string]any{"title": "second"}, "updated: title; content; hook:hooks/req.lua: title"},
		{nil, "updated; content"},
	} {
		if _, err := mgr.PatchEntity(context.Background(), created.ID,
			entity.Patch{Properties: tc.props, Content: &body}); err != nil {
			t.Fatal(err)
		}
		if got := lastSummary(sink); got != tc.want {
			t.Errorf("summary = %q, want %q", got, tc.want)
		}
		body += " again"
	}
}
