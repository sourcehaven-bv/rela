package validation

import (
	"context"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// TestCheckRule_PerEntity pins the picker contract (BUG-8KDJRFP): a
// `per: entity` rule judges only the rows the picker keeps, and without a
// picker it is a load error, never a silent per-face run. A `per: face`
// rule ignores the picker.
func TestCheckRule_PerEntity(t *testing.T) {
	t.Parallel()
	perEntity := metamodel.ValidationRule{
		Name: "needs-title", EntityType: "policy", Per: metamodel.PerEntity, Then: []string{"title!="},
	}
	perFace := perEntity
	perFace.Per = ""
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{"policy": {
		Label:      "Policy",
		Faces:      map[string]metamodel.FaceDef{"draft": {}, "published": {}},
		Properties: map[string]metamodel.PropertyDef{"title": {Type: "string"}},
	}}}
	rows := []*entity.Entity{
		{ID: "POL-1", Type: "policy", Face: "draft", Properties: map[string]any{}},
		{ID: "POL-1", Type: "policy", Face: "published", Properties: map[string]any{}},
	}
	keepPublished := func(rs []*entity.Entity) []*entity.Entity {
		var out []*entity.Entity
		for _, e := range rs {
			if e.Face == "published" {
				out = append(out, e)
			}
		}
		return out
	}
	deps := lua.ReadDeps{Meta: meta, World: store.TrivialScope()}
	ctx := context.Background()

	t.Run("judges the picked row", func(t *testing.T) {
		t.Parallel()
		got := New(meta, deps).WithEntityRows(keepPublished).CheckRule(ctx, perEntity, rows, nil)
		if len(got.Violations) != 1 || got.Violations[0].Face != "published" {
			t.Fatalf("violations = %+v, want one on published", got.Violations)
		}
	})
	t.Run("no picker is a load error", func(t *testing.T) {
		t.Parallel()
		got := New(meta, deps).CheckRule(ctx, perEntity, rows, nil)
		if len(got.Violations) != 0 || len(got.LoadErrors) != 1 ||
			!strings.Contains(got.LoadErrors[0].Message, "per: entity") {

			t.Fatalf("result = %+v, want one per: entity load error", got)
		}
	})
	t.Run("per face ignores the picker", func(t *testing.T) {
		t.Parallel()
		got := New(meta, deps).WithEntityRows(keepPublished).CheckRule(ctx, perFace, rows, nil)
		if len(got.Violations) != 2 {
			t.Fatalf("violations = %+v, want one per face", got.Violations)
		}
	})
}

// TestCheckRule_SkipsLockedRows: a locked (encrypted) row handed to the
// service, as the CLI's analysis does, is never judged; its properties are
// unreadable (TKT-C9CCC13).
func TestCheckRule_SkipsLockedRows(t *testing.T) {
	t.Parallel()
	rule := metamodel.ValidationRule{Name: "needs-title", EntityType: "note", Then: []string{"title!="}}
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{"note": {
		Label: "Note", Properties: map[string]metamodel.PropertyDef{"title": {Type: "string"}},
	}}}
	rows := []*entity.Entity{
		{ID: "N-1", Type: "note", Properties: map[string]any{}},
		{ID: "N-2", Type: "note", Properties: map[string]any{}, Inaccessible: []entity.InaccessibleField{{Name: "title"}}},
	}
	got := New(meta, lua.ReadDeps{Meta: meta, World: store.TrivialScope()}).CheckRule(context.Background(), rule, rows, nil)
	if len(got.Violations) != 1 || got.Violations[0].EntityID != "N-1" {
		t.Fatalf("violations = %+v, want only N-1", got.Violations)
	}
}
