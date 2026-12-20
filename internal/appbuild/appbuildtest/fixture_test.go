package appbuildtest_test

import (
	"context"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/filelock"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/piles"
	"github.com/Sourcehaven-BV/rela/internal/piles/kvpiles"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/state"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

const metamodelYAML = `version: "1.0"
entities:
  item:
    label: Item
    plural: items
    id_prefix: "ITEM-"
    id_type: sequential
    properties:
      title:
        type: string
`

func parseTestMetamodel(t *testing.T) *metamodel.Metamodel {
	t.Helper()
	meta, err := metamodel.Parse([]byte(metamodelYAML))
	if err != nil {
		t.Fatalf("parse metamodel: %v", err)
	}
	return meta
}

func TestNew_Defaults(t *testing.T) {
	meta := parseTestMetamodel(t)

	svc := appbuildtest.New(meta)
	if svc == nil {
		t.Fatal("New returned nil")
	}
	if svc.Store() == nil {
		t.Error("Store() == nil")
	}
	if svc.Meta() != meta {
		t.Error("Meta() did not return the supplied metamodel")
	}
	if svc.EntityManager() == nil {
		t.Error("EntityManager() == nil")
	}
	if svc.Tracer() == nil {
		t.Error("Tracer() == nil")
	}
	if svc.ScriptEngine() == nil {
		t.Error("ScriptEngine() == nil")
	}
}

func TestNew_WithStore(t *testing.T) {
	meta := parseTestMetamodel(t)
	customStore := memstore.New()

	svc := appbuildtest.New(meta, appbuildtest.WithStore(customStore))
	if svc.Store() != customStore {
		t.Error("WithStore did not install the supplied store")
	}
}

// WithPileStore makes the piles service read the supplied store, so a pile
// seeded there is served on every build tag (BUG-M369RX5).
func TestNew_WithPileStore(t *testing.T) {
	ctx := principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolCLI})
	rfs, err := rooted.New(storage.NewMemFS(), "/")
	if err != nil {
		t.Fatalf("rooted fs: %v", err)
	}
	ps, err := kvpiles.New(state.NewFSKV(rfs), filelock.ProcessPrivate{})
	if err != nil {
		t.Fatalf("piles store: %v", err)
	}
	seeded := piles.Pile{ID: "PIL-SEEDED", Owner: "alice", Name: "Seeded", Created: time.Unix(0, 0), Updated: time.Unix(0, 0)}
	if err = ps.CreatePile(ctx, seeded, nil, 10, 10); err != nil {
		t.Fatalf("seed pile: %v", err)
	}

	svc := appbuildtest.New(parseTestMetamodel(t), appbuildtest.WithPileStore(ps))
	got, err := svc.Piles().Get(ctx, seeded.ID)
	if err != nil {
		t.Fatalf("Get(%s): %v", seeded.ID, err)
	}
	if got.Name != seeded.Name {
		t.Errorf("Get(%s).Name = %q, want %q", seeded.ID, got.Name, seeded.Name)
	}
}

func TestNew_NilMetaPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic on nil metamodel, got none")
		}
	}()
	_ = appbuildtest.New(nil)
}

// RR-FGJR: WithDeclarative must wire both the ACL (entitymanager
// gets it as acl.ACL) and the concrete *acl.Declarative
// (svc.ACLDeclarative() returns non-nil for the affordance resolver).
func TestNew_WithDeclarative_WiresBothACLAndDeclarative(t *testing.T) {
	meta := parseTestMetamodel(t)
	d, err := acl.NewDeclarative(&acl.Policy{}, acl.NullGraph{}, acl.NullGraphQueryer{})
	if err != nil {
		t.Fatalf("acl.NewDeclarative: %v", err)
	}

	// Constructing at all is the assertion for #1437: this is the only
	// fixture path that reaches entitymanager.New with a POLICY-backed ACL, so
	// a fixture that left CopyReadGate / CopyVisibility nil panics here rather
	// than quietly handing back a manager whose copy path reads its source
	// ungated. appbuild's TestBuildTransitionWiring_AlwaysSuppliesCopyGates proves
	// the bundle offers the gates; this proves the fixture CONSUMES them —
	// which is the half that actually broke, since the gates were available
	// and simply not passed.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("building the fixture with a compiled policy must succeed. A "+
				"panic here means a wiring site stopped taking the copy gates from "+
				"appbuild.TransitionWiring — restore them rather than relaxing the "+
				"guard in entitymanager.New (#1437).\ngot: %v", r)
		}
	}()

	svc := appbuildtest.New(meta, appbuildtest.WithDeclarative(d))
	if svc.ACL() != acl.ACL(d) {
		t.Errorf("svc.ACL() = %T, want the supplied *acl.Declarative", svc.ACL())
	}
	if svc.ACLDeclarative() != d {
		t.Errorf("svc.ACLDeclarative() = %p, want %p (the supplied Declarative)", svc.ACLDeclarative(), d)
	}
}
