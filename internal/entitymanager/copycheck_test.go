package entitymanager_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// copyCheckMeta declares a publish copy whose guard names a validation rule
// (TKT-45B6U09), next to one that names none.
const copyCheckMeta = `
version: "1"
entities:
  page:
    label: Page
    id_prefix: PAGE
    faces:
      draft: {}
      published: {}
    properties:
      title: {type: string}
      status: {type: string}
validations:
  - name: page-ready
    entity_type: page
    description: A page is ready before it is published.
    then: ["status=ready"]
copies:
  publish:
    from: page@draft
    to: page@published
    fields: all
    guard:
      permission: publish
      validations: [page-ready]
  publish-unchecked:
    from: page@draft
    to: page@published
    fields: all
    guard:
      permission: publish
`

func newCopyCheckManager(t *testing.T) (*entitymanager.Manager, store.Store) {
	t.Helper()
	mgr, st := newCopyListManager(t, allowGuard{allow: true}, withMeta(copyCheckMeta))
	seedPage(context.Background(), t, st)
	return mgr, st
}

func publishedExists(ctx context.Context, t *testing.T, st store.Store) bool {
	t.Helper()
	_, err := st.GetEntity(ctx, entity.Ref{ID: "PAGE-1", Face: entity.Face("published")})
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrNotFound):
		return false
	default:
		t.Fatalf("GetEntity: %v", err)
		return false
	}
}

func TestCopyChecks_RefuseWithFindingsAndWriteNothing(t *testing.T) {
	ctx := context.Background()
	mgr, st := newCopyCheckManager(t)
	var calls []entitymanager.CopySource
	var rules []string
	findings := []entitymanager.CopyFinding{
		{Rule: "page-ready", Message: "RISK-1 has no treatment plan"},
		{Rule: "page-ready", Message: "RISK-2 has no treatment plan"},
	}
	aff, err := entitymanager.NewCopyAffordances(mgr, stubEdgeGate{},
		stubChecker{findings: findings, calls: &calls, rules: &rules})
	if err != nil {
		t.Fatal(err)
	}

	_, err = aff.CopyState(ctx, entitymanager.CopyRequest{Definition: "publish", SourceID: "PAGE-1"})
	refused, ok := errors.AsType[*entitymanager.CopyCheckError](err)
	if !ok {
		t.Fatalf("want *CopyCheckError, got %v", err)
	}
	if refused.Definition != "publish" || len(refused.Findings) != 2 {
		t.Fatalf("refusal = %+v", refused)
	}
	if publishedExists(ctx, t, st) {
		t.Fatal("a refused copy wrote the published face")
	}
	if len(calls) != 1 {
		t.Fatalf("checker called %d times, want 1", len(calls))
	}
	src := calls[0]
	if src.Entity == nil || src.Entity.ID != "PAGE-1" || src.Entity.Face != entity.Face("draft") || !src.Raw {
		t.Fatalf("checker got source %+v, want the raw draft face of PAGE-1", src)
	}
	if !slices.Equal(rules, []string{"page-ready"}) {
		t.Fatalf("checker got rules %v, want the declared page-ready", rules)
	}
}

func TestCopyChecks_PassWritesTheCopy(t *testing.T) {
	ctx := context.Background()
	mgr, st := newCopyCheckManager(t)
	aff, err := entitymanager.NewCopyAffordances(mgr, stubEdgeGate{}, stubChecker{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := aff.CopyState(ctx, entitymanager.CopyRequest{Definition: "publish", SourceID: "PAGE-1"}); err != nil {
		t.Fatalf("CopyState: %v", err)
	}
	if !publishedExists(ctx, t, st) {
		t.Fatal("the copy did not write the published face")
	}
}

func TestCopyChecks_CheckerErrorRefuses(t *testing.T) {
	ctx := context.Background()
	mgr, st := newCopyCheckManager(t)
	boom := errors.New("boom")
	aff, err := entitymanager.NewCopyAffordances(mgr, stubEdgeGate{}, stubChecker{err: boom})
	if err != nil {
		t.Fatal(err)
	}
	_, err = aff.CopyState(ctx, entitymanager.CopyRequest{Definition: "publish", SourceID: "PAGE-1"})
	if !errors.Is(err, boom) {
		t.Fatalf("want the checker's error, got %v", err)
	}
	if publishedExists(ctx, t, st) {
		t.Fatal("a refused copy wrote the published face")
	}
}

func TestCopyChecks_NotRunWithoutRules(t *testing.T) {
	ctx := context.Background()
	mgr, _ := newCopyCheckManager(t)
	var calls []entitymanager.CopySource
	aff, err := entitymanager.NewCopyAffordances(mgr, stubEdgeGate{}, stubChecker{
		findings: []entitymanager.CopyFinding{{Rule: "x", Message: "y"}}, calls: &calls,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := aff.CopyState(ctx, entitymanager.CopyRequest{
		Definition: "publish-unchecked", SourceID: "PAGE-1",
	}); err != nil {
		t.Fatalf("CopyState: %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("checker called for a copy that names no rules")
	}
}

// TestCopyChecks_ManagerCopyStateFailsClosed pins that the checker-less
// entry point refuses a copy that names rules rather than skipping them.
func TestCopyChecks_ManagerCopyStateFailsClosed(t *testing.T) {
	ctx := context.Background()
	mgr, st := newCopyCheckManager(t)
	if _, err := mgr.CopyState(ctx, entitymanager.CopyRequest{Definition: "publish", SourceID: "PAGE-1"}); err == nil {
		t.Fatal("Manager.CopyState ran a copy whose validations no checker could run")
	}
	if publishedExists(ctx, t, st) {
		t.Fatal("a refused copy wrote the published face")
	}
}

// TestCopyChecks_OffersRunNoRules pins that building the offers never runs
// the rules, and that the offer says the copy has checks.
func TestCopyChecks_OffersRunNoRules(t *testing.T) {
	ctx := context.Background()
	mgr, _ := newCopyCheckManager(t)
	var calls []entitymanager.CopySource
	aff, err := entitymanager.NewCopyAffordances(mgr, stubEdgeGate{}, stubChecker{calls: &calls})
	if err != nil {
		t.Fatal(err)
	}
	offers, err := aff.CopiesForSource(ctx, "page", "draft", "PAGE-1")
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]bool{}
	for _, o := range offers {
		checks[o.Name] = o.Checks
		if !o.Allowed {
			t.Errorf("offer %q not allowed: %s", o.Name, o.Reason)
		}
	}
	if !checks["publish"] || checks["publish-unchecked"] {
		t.Fatalf("Checks = %v, want only publish", checks)
	}
	if len(calls) != 0 {
		t.Fatalf("building offers called the checker %d times", len(calls))
	}
}
