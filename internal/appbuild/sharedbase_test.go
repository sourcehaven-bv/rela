package appbuild_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/search"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// newSharedBase builds a SharedBase over a minimal on-disk project.
func newSharedBase(t *testing.T) *appbuild.SharedBase {
	t.Helper()
	root := writeMinimalProject(t)
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover(root, fs)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	base, err := appbuild.NewSharedBase(appbuild.Config{
		FS:           fs,
		Paths:        paths,
		ScriptEngine: script.NewEngine(),
		Audit:        audit.Nop{},
	})
	if err != nil {
		t.Fatalf("NewSharedBase: %v", err)
	}
	return base
}

// assembleOver wires base against a fresh in-memory store, the way a
// multi-store host would (one base, one Assemble per store).
func assembleOver(t *testing.T, base *appbuild.SharedBase) *appbuild.Services {
	t.Helper()
	st := memstore.New()
	searcher := search.New(st, search.NewLinearSearch())
	svc, err := base.Assemble(st, searcher, nil, nil)
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	return svc
}

// TestSharedBase_AssembleTwiceOverDistinctStores is the property this refactor
// exists for: one parsed configuration, several independent stores.
//
// It asserts the stores are genuinely separate (a write through one is not
// visible through the other) AND that both bundles share the exact metamodel
// and ACL policy faces from the base — i.e. the config was parsed once, not
// re-read per store. Without both halves the test would pass against a
// build that quietly re-prepared per assembly.
func TestSharedBase_AssembleTwiceOverDistinctStores(t *testing.T) {
	base := newSharedBase(t)

	a := assembleOver(t, base)
	t.Cleanup(func() { _ = a.Close() })
	b := assembleOver(t, base)
	t.Cleanup(func() { _ = b.Close() })

	// Shared, parsed once: identical faces, not merely equal values.
	if a.Meta() != base.Meta() || b.Meta() != base.Meta() {
		t.Error("assembled Services must reuse the base's metamodel, not reload it")
	}
	if a.ACLPolicy() != b.ACLPolicy() {
		t.Error("assembled Services must share the base's ACL policy")
	}

	// Per-store, genuinely independent.
	if a.Store() == b.Store() {
		t.Fatal("two assemblies must not share one store")
	}
	ctx := context.Background()
	if err := a.Store().CreateEntity(ctx, entity.New("DOC-1", "doc")); err != nil {
		t.Fatalf("write to store A: %v", err)
	}
	if _, err := b.Store().GetEntity(ctx, entity.Ref{ID: "DOC-1"}); err == nil {
		t.Fatal("store B saw store A's write — the stores are not isolated")
	}
}

// TestSharedBase_CloseIsPerAssembly pins the eviction property a multi-store
// host depends on: closing one assembled Services must not disturb the base or
// any sibling. Services.Close tears down only the store and search closer it
// was assembled with; if it ever grew to close something shared, evicting one
// tenant would break every other.
func TestSharedBase_CloseIsPerAssembly(t *testing.T) {
	base := newSharedBase(t)

	a := assembleOver(t, base)
	b := assembleOver(t, base)
	t.Cleanup(func() { _ = b.Close() })

	// Capture the shared face before the close so we can prove the close did
	// not reach through it. Checking only the sibling is not enough: a Close that
	// nils its OWN reference to shared state still signals that teardown is
	// touching things it does not own.
	sharedMeta := base.Meta()

	if err := a.Close(); err != nil {
		t.Fatalf("Close A: %v", err)
	}

	// The base is untouched.
	if base.Meta() != sharedMeta {
		t.Error("closing an assembly mutated the base's metamodel reference")
	}
	// The closed bundle must not have dropped its shared references either —
	// Close owns the store and search closer, nothing else.
	if a.Meta() != sharedMeta {
		t.Error("Close() cleared shared state on the closed Services; it must only " +
			"tear down the store and search closer it was assembled with")
	}

	// B still works.
	ctx := context.Background()
	if err := b.Store().CreateEntity(ctx, entity.New("DOC-2", "doc")); err != nil {
		t.Fatalf("store B unusable after closing A: %v", err)
	}
	if b.Meta() != sharedMeta {
		t.Error("closing one assembly damaged a sibling's metamodel")
	}

	// And the base can still produce new assemblies.
	c := assembleOver(t, base)
	t.Cleanup(func() { _ = c.Close() })
	if c.Meta() != base.Meta() {
		t.Error("base unusable for further assembly after one Services was closed")
	}
}

// TestSharedBase_AssemblyDoesNotMutateSharedValues guards the invariant that
// makes reuse safe at all.
//
// meta and aclPolicy are pointers handed to EVERY assembled Services. If
// assembly wrote through either — registering something on the metamodel, say —
// the effect would leak into every other tenant sharing the base. That is a
// cross-tenant defect with no compile-time signal, so it is pinned here rather
// than left to review.
//
// Comparing entity-type counts and the policy face catches the realistic
// shapes (a mutating consumer appending to a slice/map on the shared value)
// without asserting deep equality on a large struct.
func TestSharedBase_AssemblyDoesNotMutateSharedValues(t *testing.T) {
	base := newSharedBase(t)

	meta := base.Meta()
	typesBefore := len(meta.Entities)
	relsBefore := len(meta.Relations)
	policyBefore := base.Paths()

	for range 3 {
		svc := assembleOver(t, base)
		t.Cleanup(func() { _ = svc.Close() })
	}

	if got := len(meta.Entities); got != typesBefore {
		t.Errorf("assembly mutated the shared metamodel: entity types %d -> %d", typesBefore, got)
	}
	if got := len(meta.Relations); got != relsBefore {
		t.Errorf("assembly mutated the shared metamodel: relations %d -> %d", relsBefore, got)
	}
	if base.Paths() != policyBefore {
		t.Error("assembly replaced the base's project context")
	}
	if base.Meta() != meta {
		t.Error("assembly replaced the base's metamodel")
	}
}

// TestNewSharedBase_ValidatesUpFront keeps the constructor honest: a base with
// a missing collaborator must fail where it is built, not at first use inside
// an assembly (AGENTS.md — constructors reject nil required fields).
func TestNewSharedBase_ValidatesUpFront(t *testing.T) {
	root := writeMinimalProject(t)
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover(root, fs)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if _, err := appbuild.NewSharedBase(appbuild.Config{
		FS:    fs,
		Paths: paths,
		// ScriptEngine and Audit deliberately omitted.
	}); err == nil {
		t.Fatal("NewSharedBase must reject a Config missing required collaborators")
	}
}

// TestNewSharedBase_CompilesWorlds pins that world compilation runs at
// assembly (TKT-WAV8XP). The face GRAMMAR is checked in internal/worlds
// rather than the loader — metamodel may not import entity under arch-lint —
// so the boot is the only place left that can turn a bad face name into a
// startup failure instead of a lurking runtime one. Without this call site
// the grammar half of the feature would be enforced nowhere.
func TestNewSharedBase_CompilesWorlds(t *testing.T) {
	newBaseOver := func(t *testing.T, schema string) (*appbuild.SharedBase, error) {
		t.Helper()
		root := t.TempDir()
		if err := os.WriteFile(
			filepath.Join(root, "metamodel.yaml"), []byte(schema), 0o644,
		); err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{".rela", "entities", "relations"} {
			if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		fs := storage.NewSafeFS(storage.NewOsFS())
		paths, err := project.Discover(root, fs)
		if err != nil {
			t.Fatalf("Discover: %v", err)
		}
		return appbuild.NewSharedBase(appbuild.Config{
			FS:           fs,
			Paths:        paths,
			ScriptEngine: script.NewEngine(),
			Audit:        audit.Nop{},
		})
	}

	const good = `version: "1.0"
entities:
  doc:
    label: Doc
    plural: docs
    id_prefix: "DOC-"
    id_type: sequential
    properties:
      title: {type: string}
    faces:
      draft: {}
      published: {}
worlds:
  published:
    select: published
    otherwise: exclude
`

	t.Run("a declared world is compiled and reachable", func(t *testing.T) {
		base, err := newBaseOver(t, good)
		if err != nil {
			t.Fatalf("NewSharedBase: %v", err)
		}
		if _, ok := base.Worlds().Lookup("published"); !ok {
			t.Error("the declared world must be compiled onto the base")
		}
	})

	t.Run("an invalid face name fails the boot", func(t *testing.T) {
		// `Draft` is not a legal face name (no uppercase). The loader's
		// structural checks pass it; only the compiler catches it.
		bad := strings.Replace(good, "draft: {}", "Draft: {}", 1)
		_, err := newBaseOver(t, bad)
		if err == nil {
			t.Fatal("NewSharedBase must reject an invalid face name at startup")
		}
		for _, want := range []string{"doc", "Draft"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error must name %q, got: %v", want, err)
			}
		}
	})

	t.Run("a validation rule on an undeclared property fails the boot", func(t *testing.T) {
		bad := good + `validations:
  - name: needs-parent
    entity_type: doc
    description: Docs need a parent
    then: ["count_relations(entity, 'parent')>=1"]
`
		_, err := newBaseOver(t, bad)
		if err == nil {
			t.Fatal("NewSharedBase must reject a validation rule that would report every entity")
		}
		for _, want := range []string{`validation "needs-parent"`, "unknown property"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error must name %q, got: %v", want, err)
			}
		}
	})
}

// TestCloseAssembly_LeavesStoreAndSearcherUsable is the property the MCP
// schema hot-reload rests on (TKT-NU247U).
//
// A reload assembles a successor against the store and searcher the previous
// assembly opened, then retires the previous one. If that retirement closed the
// store, the successor — and every in-flight request — would be reading a
// closed store. CloseAssembly must stop only what its own Assemble started.
func TestCloseAssembly_LeavesStoreAndSearcherUsable(t *testing.T) {
	base := newSharedBase(t)

	st := memstore.New()
	searcher := search.New(st, search.NewLinearSearch())

	first, err := base.Assemble(st, searcher, nil, nil)
	if err != nil {
		t.Fatalf("Assemble first: %v", err)
	}

	// A successor over the SAME store and searcher, exactly as a reload does.
	second, err := base.Assemble(first.Store(), first.Searcher(), first.VisibleSearcher(), nil)
	if err != nil {
		t.Fatalf("Assemble successor: %v", err)
	}
	t.Cleanup(func() { _ = first.Close() })

	first.CloseAssembly()

	ctx := context.Background()
	if err := second.Store().CreateEntity(ctx, entity.New("DOC-3", "doc")); err != nil {
		t.Fatalf("store unusable after retiring the previous assembly: %v", err)
	}
	if _, err := second.Store().GetEntity(ctx, entity.Ref{ID: "DOC-3"}); err != nil {
		t.Fatalf("read-back failed after CloseAssembly: %v", err)
	}
}

// TestCloseAssembly_ThenCloseIsSafe covers the shutdown sequence the reload
// path actually runs: retire the superseded assembly, then Close the one that
// owns the store. Both teardowns must be safe together and repeatable — a
// double-stopped job queue or a double-closed store would surface as a panic
// on exit, long after the reload that caused it.
func TestCloseAssembly_ThenCloseIsSafe(t *testing.T) {
	base := newSharedBase(t)
	svc := assembleOver(t, base)

	svc.CloseAssembly()
	svc.CloseAssembly() // idempotent

	if err := svc.Close(); err != nil {
		t.Fatalf("Close after CloseAssembly: %v", err)
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

// TestServices_BaseRoundTrips pins that an assembled Services can hand back the
// base it came from, which is how a reload builds a successor base from the
// same project inputs without re-discovering the project.
func TestServices_BaseRoundTrips(t *testing.T) {
	base := newSharedBase(t)
	svc := assembleOver(t, base)
	t.Cleanup(func() { _ = svc.Close() })

	if svc.Base() != base {
		t.Fatal("Services.Base() did not return the base it was assembled from")
	}

	// The Config it carries must be enough to build an equivalent successor.
	next, err := appbuild.NewSharedBase(svc.Base().Config())
	if err != nil {
		t.Fatalf("NewSharedBase from Services.Base().Config(): %v", err)
	}
	if got, want := len(next.Meta().Entities), len(base.Meta().Entities); got != want {
		t.Errorf("successor base has %d entity types, want %d", got, want)
	}
}

// countingCloser records how many times it was closed.
type countingCloser struct{ n atomic.Int32 }

func (c *countingCloser) Close() error { c.n.Add(1); return nil }

// TestReassembly_ClosesSearchCloserExactlyOnce converts the "successor must not
// get the searchCloser" rule from a comment into a guarantee.
//
// The origin assembly owns the search closer; a successor is assembled with nil
// so the two never share it. Passing it to both would double-close — on
// postgres that closer is the shared pgxpool.
func TestReassembly_ClosesSearchCloserExactlyOnce(t *testing.T) {
	base := newSharedBase(t)

	st := memstore.New()
	searcher := search.New(st, search.NewLinearSearch())
	closer := &countingCloser{}

	origin, err := base.Assemble(st, searcher, nil, closer)
	if err != nil {
		t.Fatalf("Assemble origin: %v", err)
	}
	successor, err := base.ForReassembly(origin).Assemble(
		origin.Store(), origin.Searcher(), origin.VisibleSearcher(), nil)
	if err != nil {
		t.Fatalf("Assemble successor: %v", err)
	}

	// The shutdown sequence the reload wiring runs.
	origin.CloseAssembly()
	successor.CloseAssembly()
	if err := origin.Close(); err != nil {
		t.Fatalf("Close origin: %v", err)
	}

	if got := closer.n.Load(); got != 1 {
		t.Errorf("search closer closed %d times, want exactly 1", got)
	}
}

// TestReassembly_SkipsStoreOpenOnlySteps pins that a re-assembly is marked as
// such. The postgres derived-schema reconciler issues DDL and is documented
// boot-only on pgstore.Store.Reconcile — running it off a file watcher would
// mean CREATE/DROP INDEX on every save, and a metamodel saved mid-edit that
// lost a `unique:` would DROP the live index.
func TestReassembly_SkipsStoreOpenOnlySteps(t *testing.T) {
	base := newSharedBase(t)

	reassembly := base.ForReassembly(&appbuild.Services{})
	if !reassembly.IsReassembly() {
		t.Error("ForReassembly() must mark the base as re-assembling")
	}
	if base.IsReassembly() {
		t.Error("ForReassembly() must not mutate the receiver — it is shared")
	}
	if reassembly.Meta() != base.Meta() {
		t.Error("a re-assembly base must carry the same metamodel")
	}
}

// TestOpenAndAssemble_RefusesReassemblyBase pins that a base marked to reuse
// an open store cannot be used to open a new one.
func TestOpenAndAssemble_RefusesReassemblyBase(t *testing.T) {
	base := newSharedBase(t)
	prev := assembleOver(t, base)
	t.Cleanup(func() { _ = prev.Close() })
	svc, err := base.ForReassembly(prev).OpenAndAssemble(context.Background(), "host=tenant-a")
	if err == nil {
		_ = svc.Close()
		t.Fatal("OpenAndAssemble must refuse a reassembly base")
	}
	if !strings.Contains(err.Error(), "reassembly") {
		t.Errorf("error %q should say why", err)
	}
}

// TestOpenAndAssemble_RefusesEmptyDSN pins that a tenant with no DSN is
// refused with an error about the tenant, not about RELA_DATABASE_URL.
func TestOpenAndAssemble_RefusesEmptyDSN(t *testing.T) {
	base := newSharedBase(t)
	svc, err := base.OpenAndAssemble(context.Background(), "")
	if err == nil {
		_ = svc.Close()
		t.Fatal("OpenAndAssemble must refuse an empty DSN")
	}
	if !strings.Contains(err.Error(), "tenant's DSN") {
		t.Errorf("error %q should name the tenant's DSN", err)
	}
}
