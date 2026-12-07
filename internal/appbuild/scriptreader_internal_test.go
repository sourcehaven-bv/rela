package appbuild

import (
	"context"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/store"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/tracer/tracertest"
	"github.com/Sourcehaven-BV/rela/internal/worlds"
)

// scriptEntityReader / scriptTracer back BOTH the Services accessors and
// the cascade (automation) read deps built in assemble. The cascade bundle
// is captured inside a LuaScriptRunner with no accessor, so these
// package-internal tests pin the shared helpers directly — if a wiring
// site stops calling them, the black-box tests in luawiring_test.go catch
// that for the paths they cover (RR-QS4WQV).

const cascadePolicy = `
roles:
  viewer:
    read: [ticket]
assignments:
  alice: viewer
`

func mustDeclarative(t *testing.T, st *memstore.MemStore) *acl.Declarative {
	t.Helper()
	var policy acl.Policy
	if err := yaml.Unmarshal([]byte(cascadePolicy), &policy); err != nil {
		t.Fatalf("unmarshal policy: %v", err)
	}
	d, err := acl.NewDeclarative(&policy, aclstore.MustNewGraph(st), st)
	if err != nil {
		t.Fatalf("NewDeclarative: %v", err)
	}
	return d
}

func seedCascadeWorld(t *testing.T) *memstore.MemStore {
	t.Helper()
	st := memstore.New()
	for _, e := range []*entity.Entity{
		{ID: "TKT-1", Type: "ticket", Properties: map[string]any{"title": "Readable"}},
		{ID: "SEC-1", Type: "secret", Properties: map[string]any{"title": "Classified"}},
	} {
		if err := st.CreateEntity(context.Background(), e); err != nil {
			t.Fatalf("seed %s: %v", e.ID, err)
		}
	}
	return st
}

// TestScriptEntityReader_GatesOnActingIdentity pins the helper the cascade
// path uses: an automation triggered by alice reads ALICE's view, so an
// entity she cannot see stays invisible to the automation (DEC-O59WM4).
func TestScriptEntityReader_GatesOnActingIdentity(t *testing.T) {
	st := seedCascadeWorld(t)
	d := mustDeclarative(t, st)
	rd := scriptEntityReader(st, d, nil, worlds.Compiled{}, nil)

	ctx := acltest.Bind(principal.With(context.Background(), principal.Principal{
		User: "alice", Tool: principal.ToolDataEntry,
	}), t, d)

	if _, err := rd.GetAddress(ctx, "TKT-1"); err != nil {
		t.Errorf("granted entity unreadable: %v", err)
	}
	if _, err := rd.GetAddress(ctx, "SEC-1"); err == nil {
		t.Error("cascade reads are NOT gated — an automation read an entity the " +
			"triggering user cannot see")
	}
}

// TestScriptEntityReader_NoPolicyIsPassThrough pins the NopACL path:
// without a Declarative, reads are UNGATED — behavior byte-identical to
// pre-ACL.
//
// Asserted behaviorally, not by identity with the raw store. Since
// TKT-1WV50C the helper returns visibility.Unrestricted(st).WithWorld(visibility.WorldOf(store.TrivialScope())) so that the
// NopACL path — the largest ungated surface in the tree — shows up in
// `grep -rn visibility.Unrestricted`. That is a naming change, not a
// behavior change, and this test pins the behavior.
func TestScriptEntityReader_NoPolicyIsPassThrough(t *testing.T) {
	st := seedCascadeWorld(t)
	ctx := context.Background()

	rd := scriptEntityReader(st, nil, nil, worlds.Compiled{}, nil)
	if rd == nil {
		t.Fatal("scriptEntityReader returned nil with no policy")
	}
	// SEC-1 is the entity the gated tests above prove is HIDDEN under a
	// policy. With no policy it must be readable: that is what ungated means.
	for _, id := range []string{"TKT-1", "SEC-1"} {
		if _, err := st.GetEntity(ctx, entity.Ref{ID: id}); err != nil {
			t.Fatalf("fixture: %s missing from the raw store: %v", id, err)
		}
		if _, err := rd.GetAddress(ctx, id); err != nil {
			t.Errorf("NopACL path gated a read of %s (%v) — with no policy "+
				"every entity the store holds must be readable", id, err)
		}
	}

	if got := scriptTracer(tracertest.Must(st, store.TrivialScope()), st, nil, nil, worlds.Compiled{}); got == nil {
		t.Error("scriptTracer returned nil with no policy")
	}
}

// TestScriptTracer_GatesOnActingIdentity pins the traversal helper.
func TestScriptTracer_GatesOnActingIdentity(t *testing.T) {
	st := seedCascadeWorld(t)
	if _, err := st.CreateRelation(context.Background(), entity.RelationKey{From: "TKT-1", Type: "relates", To: "SEC-1"}, nil); err != nil {
		t.Fatalf("seed relation: %v", err)
	}
	d := mustDeclarative(t, st)
	tr := scriptTracer(tracertest.Must(st, store.TrivialScope()), st, d, nil, worlds.Compiled{})

	ctx := acltest.Bind(principal.With(context.Background(), principal.Principal{
		User: "alice", Tool: principal.ToolDataEntry,
	}), t, d)
	got := tr.TraceFrom(ctx, "TKT-1", 2)
	if got == nil {
		t.Fatal("visible root pruned from trace")
	}
	for _, child := range got.Children {
		if child.ID == "SEC-1" {
			t.Error("cascade traversal is NOT gated — a hidden node reached the automation")
		}
	}
}
