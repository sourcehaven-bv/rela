package entitymanager_test

import (
	"context"
	"errors"
	"slices"
	"strings"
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

const rowRefsSchema = `version: "1.0"
entities:
  recipe:
    label: Recipe
    id_prefix: "REC-"
    properties:
      name: {type: string}
      lines:
        type: rows
        rows:
          max: 10
          fields:
            item: {type: string}
            qty: {type: integer}
          refs:
            item: uses
  ingredient:
    label: Ingredient
    id_prefix: "ING-"
    properties:
      name: {type: string}
  tool:
    label: Tool
    id_prefix: "TOOL-"
    properties:
      name: {type: string}
relations:
  uses:
    label: uses
    from: [recipe]
    to: [ingredient]
`

func rowRefsManager(t *testing.T, a acl.ACL) (*entitymanager.Manager, store.Store) {
	t.Helper()
	return rowRefsManagerAudit(t, a, audit.Nop{})
}

func rowRefsManagerAudit(t *testing.T, a acl.ACL, sink audit.Audit) (*entitymanager.Manager, store.Store) {
	t.Helper()
	meta, err := metamodel.Parse([]byte(rowRefsSchema))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	st := memstore.New()
	seedHidden(t, st, []*entity.Entity{
		entity.New("ING-1", "ingredient"),
		entity.New("ING-2", "ingredient"),
		entity.New("ING-9", "ingredient"),
		entity.New("TOOL-1", "tool"),
	}, nil)
	mgr, err := entitymanager.New(entitymanager.Deps{
		Store: st, Meta: meta, Templater: nopTemplater{},
		Audit: sink, ACL: a,
		Transitions: transitions.NoTransitions(),
		FieldGate:   entitymanager.AllowAllFieldGate{},
		AnchorGuard: entitymanager.NopAnchorGuard{},
		Copies: entitymanager.CopyDeps{
			ReadGate:   entitymanager.AllowAllCopyReadGate{},
			Visibility: allowAllCopyVisibility(t, st),
		},
	})
	if err != nil {
		t.Fatalf("entitymanager.New: %v", err)
	}
	return mgr, st
}

func lines(items ...string) []any {
	out := make([]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{"item": it, "qty": 1})
	}
	return out
}

func usesTargets(t *testing.T, st store.Store, from string) []string {
	t.Helper()
	var out []string
	for r, err := range st.ListRelations(context.Background(), store.RelationQuery{Type: "uses"}) {
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if from == "" || r.From == from {
			out = append(out, r.To)
		}
	}
	slices.Sort(out)
	return out
}

func TestRowRefs_SyncEdges(t *testing.T) {
	t.Parallel()
	mgr, st := rowRefsManager(t, hideOneACL{})
	ctx := writer()
	res, err := mgr.CreateEntity(ctx, &entity.Entity{Type: "recipe",
		Properties: map[string]any{"lines": lines("ING-1", "ING-2", "ING-1", "")}}, entity.CreateOptions{})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	id := res.Entity.ID
	if got := usesTargets(t, st, id); !slices.Equal(got, []string{"ING-1", "ING-2"}) {
		t.Fatalf("after create edges = %v", got)
	}
	if _, err := mgr.PatchEntity(ctx, id, entity.Patch{
		Properties: map[string]any{"lines": lines("ING-2", "ING-9")}}); err != nil {
		t.Fatalf("patch: %v", err)
	}
	if got := usesTargets(t, st, id); !slices.Equal(got, []string{"ING-2", "ING-9"}) {
		t.Fatalf("after patch edges = %v", got)
	}
	if _, err := mgr.PatchEntity(ctx, id, entity.Patch{Properties: map[string]any{"name": "soup"}}); err != nil {
		t.Fatalf("patch name: %v", err)
	}
	if got := usesTargets(t, st, id); !slices.Equal(got, []string{"ING-2", "ING-9"}) {
		t.Fatalf("unrelated patch changed edges: %v", got)
	}
}

func TestRowRefs_UnchangedCellKeepsHandEditedEdges(t *testing.T) {
	t.Parallel()
	mgr, st := rowRefsManager(t, hideOneACL{})
	ctx := writer()
	res, err := mgr.CreateEntity(ctx, &entity.Entity{Type: "recipe",
		Properties: map[string]any{"lines": lines("ING-1")}}, entity.CreateOptions{})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	id := res.Entity.ID
	if err := mgr.DeleteRelation(ctx, entity.RelationKey{From: id, Type: "uses", To: "ING-1"}); err != nil {
		t.Fatalf("direct delete of a derived edge: %v", err)
	}
	if _, err := mgr.PatchEntity(ctx, id, entity.Patch{
		Properties: map[string]any{"lines": lines("ING-1", "ING-2")}}); err != nil {
		t.Fatalf("patch: %v", err)
	}
	if got := usesTargets(t, st, id); !slices.Equal(got, []string{"ING-2"}) {
		t.Fatalf("edges = %v, want only the added ING-2", got)
	}
}

func TestRowRefs_AddedRefMustBeReadableTarget(t *testing.T) {
	t.Parallel()
	sink := audit.NewMemory()
	mgr, st := rowRefsManagerAudit(t, hideOneACL{hidden: "ING-9"}, sink)
	ctx := writer()
	create := func(ref string) error {
		_, err := mgr.CreateEntity(ctx, &entity.Entity{Type: "recipe",
			Properties: map[string]any{"lines": lines(ref)}}, entity.CreateOptions{})
		return err
	}
	hidden, missing := create("ING-9"), create("ING-404")
	var verr *entitymanager.ValidationError
	if !errors.As(hidden, &verr) {
		t.Fatalf("hidden ref = %v, want a validation error", hidden)
	}
	if got, want := strings.ReplaceAll(hidden.Error(), "ING-9", "ING-404"), missing.Error(); got != want {
		t.Fatalf("hidden and missing differ:\n%s\n%s", got, want)
	}
	if err := create("TOOL-1"); !errors.As(err, &verr) {
		t.Fatalf("wrong target type = %v, want a validation error", err)
	}
	if n := len(usesTargets(t, st, "")); n != 0 {
		t.Fatalf("refused creates wrote %d edges", n)
	}
}

func TestRowRefs_HiddenStoredRefBlocksChange(t *testing.T) {
	t.Parallel()
	sink := audit.NewMemory()
	mgr, st := rowRefsManagerAudit(t, hideOneACL{hidden: "ING-9"}, sink)
	ctx := writer()
	rec := entity.New("REC-1", "recipe")
	rec.Properties["lines"] = lines("ING-1", "ING-9")
	seedHidden(t, st, []*entity.Entity{rec}, nil)
	res := &entity.CreateResult{Entity: rec}
	var err error
	_, err = mgr.PatchEntity(ctx, res.Entity.ID, entity.Patch{
		Properties: map[string]any{"lines": lines("ING-1")}})
	var forbidden *acl.ForbiddenError
	if !errors.As(err, &forbidden) {
		t.Fatalf("patch over a hidden ref = %v, want forbidden", err)
	}
	if n := countDenied(sink); n != 1 {
		t.Fatalf("denied-write records = %d, want 1", n)
	}
	if _, err := mgr.PatchEntity(ctx, res.Entity.ID, entity.Patch{
		Properties: map[string]any{"name": "ok"}}); err != nil {
		t.Fatalf("patch of another property: %v", err)
	}
}

func TestRowRefs_EdgeCheckRunsAsWriter(t *testing.T) {
	t.Parallel()
	mgr, st := rowRefsManager(t, denyRelateACL{})
	_, err := mgr.CreateEntity(context.Background(), &entity.Entity{Type: "recipe",
		Properties: map[string]any{"lines": lines("ING-1")}}, entity.CreateOptions{})
	var forbidden *acl.ForbiddenError
	if !errors.As(err, &forbidden) {
		t.Fatalf("create = %v, want forbidden", err)
	}
	if n := len(usesTargets(t, st, "")); n != 0 {
		t.Fatalf("wrote %d edges", n)
	}
}

func TestRowRefs_RemovalNeedsDeletePermission(t *testing.T) {
	t.Parallel()
	mgr, st := rowRefsManager(t, denyUnrelateACL{})
	ctx := writer()
	res, err := mgr.CreateEntity(ctx, &entity.Entity{Type: "recipe",
		Properties: map[string]any{"lines": lines("ING-1")}}, entity.CreateOptions{})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	_, err = mgr.PatchEntity(ctx, res.Entity.ID, entity.Patch{Properties: map[string]any{"lines": lines()}})
	var forbidden *acl.ForbiddenError
	if !errors.As(err, &forbidden) {
		t.Fatalf("patch = %v, want forbidden", err)
	}
	if got := usesTargets(t, st, res.Entity.ID); !slices.Equal(got, []string{"ING-1"}) {
		t.Fatalf("edges = %v", got)
	}
}

// denyUnrelateACL refuses every relation delete and allows everything else.
type denyUnrelateACL struct{ acl.NopACL }

func (denyUnrelateACL) AuthorizeWrite(_ context.Context, req acl.WriteRequest) acl.Decision {
	if _, rel := req.Subject.(acl.RelationSubject); rel && req.Op == acl.OpDelete {
		return acl.Decision{Reason: "no unlink", RuleKind: "test", RuleID: "-"}
	}
	return acl.Decision{Allow: true}
}

// denyRelateACL refuses every relation create and allows everything else.
type denyRelateACL struct{ acl.NopACL }

func (denyRelateACL) AuthorizeWrite(_ context.Context, req acl.WriteRequest) acl.Decision {
	if _, rel := req.Subject.(acl.RelationSubject); rel && req.Op == acl.OpCreate {
		return acl.Decision{Reason: "no relate", RuleKind: "test", RuleID: "-"}
	}
	return acl.Decision{Allow: true}
}

func TestRowRefs_CreateProbeNamesTheSource(t *testing.T) {
	t.Parallel()
	mgr, st := rowRefsManager(t, denyFromACL{from: "REC-7"})
	_, err := mgr.CreateEntity(writer(), &entity.Entity{Type: "recipe",
		Properties: map[string]any{"lines": lines("ING-1")}}, entity.CreateOptions{ID: "REC-7"})
	var forbidden *acl.ForbiddenError
	if !errors.As(err, &forbidden) {
		t.Fatalf("create = %v, want forbidden", err)
	}
	if _, gerr := st.GetEntity(context.Background(), entity.Ref{ID: "REC-7"}); gerr == nil {
		t.Fatal("refused create wrote the entity")
	}
}

// denyFromACL refuses relation creates from one source id.
type denyFromACL struct {
	acl.NopACL
	from string
}

func (d denyFromACL) AuthorizeWrite(_ context.Context, req acl.WriteRequest) acl.Decision {
	if s, rel := req.Subject.(acl.RelationSubject); rel && s.FromID == d.from {
		return acl.Decision{Reason: "no relate", RuleKind: "test", RuleID: "-"}
	}
	return acl.Decision{Allow: true}
}

func TestRowRefs_TransportEdgeGate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		create, remove bool
		before, after  []string
		wantDenied     bool
	}{
		{"create refused", false, true, nil, []string{"ING-1"}, true},
		{"remove refused", true, false, []string{"ING-1"}, nil, true},
		{"both allowed", true, true, []string{"ING-1"}, []string{"ING-2"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sink := audit.NewMemory()
			mgr, st := rowRefsManagerAudit(t, acl.NopACL{}, sink)
			rec := entity.New("REC-1", "recipe")
			rec.Properties["lines"] = lines(tc.before...)
			seedHidden(t, st, []*entity.Entity{rec}, nil)
			ctx := entitymanager.WithRowRefEdgeGate(writer(), edgeGate{tc.create, tc.remove})
			_, err := mgr.PatchEntity(ctx, "REC-1", entity.Patch{Properties: map[string]any{"lines": lines(tc.after...)}})
			var forbidden *acl.ForbiddenError
			if got := errors.As(err, &forbidden); got != tc.wantDenied {
				t.Fatalf("patch = %v, want denied %v", err, tc.wantDenied)
			}
			if got := countDenied(sink) == 1; got != tc.wantDenied {
				t.Fatalf("denied-write recorded = %v, want %v", got, tc.wantDenied)
			}
		})
	}
}

type edgeGate struct{ create, remove bool }

func (g edgeGate) RelationCreatable(context.Context, *entity.Entity, string) (bool, error) {
	return g.create, nil
}

func (g edgeGate) RelationRemovable(context.Context, *entity.Entity, string) (bool, error) {
	return g.remove, nil
}

func countDenied(sink *audit.Memory) int {
	n := 0
	for _, r := range sink.Records() {
		if r.Op == audit.OpDeniedWrite {
			n++
		}
	}
	return n
}
