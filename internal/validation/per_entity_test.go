package validation

import (
	"context"
	"slices"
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

// TestCheckRule_LockedRowsReportedNotJudged pins TKT-C9CCC13 on the path
// the CLI takes, where locked (encrypted) rows reach the service: a locked
// row is never judged, it is reported as unread, and a `per: entity` rule
// whose preferred row is locked judges a face that can be read.
func TestCheckRule_LockedRowsReportedNotJudged(t *testing.T) {
	t.Parallel()
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{"policy": {
		Label:      "Policy",
		Faces:      map[string]metamodel.FaceDef{"draft": {}, "published": {}},
		Properties: map[string]metamodel.PropertyDef{"title": {Type: "string"}},
	}}}
	locked := []entity.InaccessibleField{{Name: "title"}}
	rows := []*entity.Entity{
		{ID: "POL-1", Type: "policy", Face: "published", Properties: map[string]any{}, Inaccessible: locked},
		{ID: "POL-1", Type: "policy", Face: "draft", Properties: map[string]any{}},
	}
	firstPerID := func(rs []*entity.Entity) []*entity.Entity {
		seen := map[string]bool{}
		var out []*entity.Entity
		for _, e := range rs {
			if !seen[e.ID] {
				seen[e.ID] = true
				out = append(out, e)
			}
		}
		return out
	}
	deps := lua.ReadDeps{Meta: meta, World: store.TrivialScope()}
	for _, per := range []string{metamodel.PerFace, metamodel.PerEntity} {
		t.Run(per, func(t *testing.T) {
			t.Parallel()
			rule := metamodel.ValidationRule{Name: "needs-title", EntityType: "policy", Per: per, Then: []string{"title!="}}
			got := New(meta, deps).WithEntityRows(firstPerID).CheckRule(context.Background(), rule, rows, nil)
			if len(got.Violations) != 1 || got.Violations[0].Face != "draft" {
				t.Fatalf("violations = %+v, want one on the draft", got.Violations)
			}
			want := []UnreadRow{{RuleName: "needs-title", EntityID: "POL-1", Face: "published"}}
			if !slices.Equal(got.Unread, want) || !got.HasErrors() {
				t.Fatalf("unread = %+v, want %+v reported as an error", got.Unread, want)
			}
			if errs := got.Errors(); len(errs) != 1 || errs[0].Kind != ErrorKindNotChecked || errs[0].EntityID != "POL-1@published" {
				t.Fatalf("errors = %+v, want one not_checked on POL-1@published", errs)
			}
		})
	}
}
