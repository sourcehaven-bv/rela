package entitymanager_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

const d4MetaYAML = faceEdgeMetaYAML + `  owns:
    from: [policy]
    to: [control]
`

// d4Policy: "bare" holds bare-type grants, which cover only the zero face;
// "drafter" holds the draft face; "editor" holds both faces.
const d4Policy = `
roles:
  bare:
    read: ["*"]
    create: ["policy"]
    delete: ["policy", "control"]
  drafter:
    read: ["*"]
    create: ["policy@draft"]
    delete: ["policy@draft", "control"]
  editor:
    read: ["*"]
    create: ["policy@draft", "policy@published"]
    delete: ["policy@draft", "policy@published", "control"]
assignments:
  bare: bare
  drafter: drafter
  editor: editor
`

// newD4Manager seeds POL-1 at both faces, CTL-1, and POL-1 owns CTL-1, an
// identity edge.
func newD4Manager(t *testing.T, b concBackend) (*entitymanager.Manager, store.Store) {
	t.Helper()
	st := b.open(t)
	meta, err := metamodel.Parse([]byte(d4MetaYAML))
	if err != nil {
		t.Fatalf("metamodel.Parse: %v", err)
	}
	p, err := acl.LoadPolicyBytes([]byte(d4Policy))
	if err != nil {
		t.Fatalf("load policy: %v", err)
	}
	d, err := acl.NewDeclarative(p, aclstore.MustNewGraph(st), st)
	if err != nil {
		t.Fatalf("NewDeclarative: %v", err)
	}
	mgr, err := entitymanager.New(entitymanager.Deps{
		Store: st, Meta: meta, Templater: nopTemplater{}, Audit: audit.Nop{},
		ACL: d, Transitions: transitions.NoTransitions(),
		FieldGate: entitymanager.AllowAllFieldGate{},
		Copies: entitymanager.CopyDeps{
			ReadGate:   entitymanager.AllowAllCopyReadGate{},
			Visibility: allowAllCopyVisibility(t, st),
		},
		Observers: entitymanager.WriteObservers{
			Versions: &fakeRecorder{},
		},
		AnchorGuard: entitymanager.NopAnchorGuard{},
	})
	if err != nil {
		t.Fatalf("entitymanager.New: %v", err)
	}
	ctx := context.Background()
	for _, e := range []*entity.Entity{
		policyFace("draft"), policyFace("published"),
		{ID: "CTL-1", Type: "control", Properties: map[string]any{"title": "Badge"}},
	} {
		if err := st.CreateEntity(ctx, e); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if _, err := st.CreateRelation(ctx, entity.RelationKey{From: "POL-1", Type: "owns", To: "CTL-1"}, nil); err != nil {
		t.Fatalf("seed owns: %v", err)
	}
	return mgr, st
}

// An identity edge from a faced source belongs to the whole family (D4). A
// bare-type grant covers only the zero face, which a faced type does not
// store, so it is not enough.
func TestCreateRelation_IdentityEdgeOnFacedSourceNeedsEveryFace(t *testing.T) {
	for _, b := range concBackends {
		t.Run(b.name, func(t *testing.T) {
			for _, tc := range []struct {
				user  string
				allow bool
			}{{"bare", false}, {"drafter", false}, {"editor", true}} {
				t.Run(tc.user, func(t *testing.T) {
					mgr, st := newD4Manager(t, b)
					if err := st.CreateEntity(context.Background(), &entity.Entity{
						ID: "CTL-2", Type: "control", Properties: map[string]any{"title": "Lock"},
					}); err != nil {
						t.Fatalf("seed: %v", err)
					}
					_, err := mgr.CreateRelation(entitymanager.BindAs(asUser(tc.user), t, mgr), entity.RelationKey{From: "POL-1", Type: "owns", To: "CTL-2"},
						entity.RelationOptions{})
					if tc.allow && err != nil {
						t.Fatalf("CreateRelation: %v", err)
					}
					if !tc.allow && !errors.Is(err, acl.ErrForbidden) {
						t.Fatalf("CreateRelation err = %v, want ErrForbidden", err)
					}
				})
			}
		})
	}
}

// A content edge from a faced source must name its face, whatever the
// caller's grants: a zero tail would belong to no face.
func TestCreateRelation_ContentEdgeOnFacedSourceNeedsAFace(t *testing.T) {
	for _, b := range concBackends {
		t.Run(b.name, func(t *testing.T) {
			mgr, _ := newD4Manager(t, b)
			_, err := mgr.CreateRelation(entitymanager.BindAs(asUser("editor"), t, mgr), entity.RelationKey{From: "POL-1", Type: "implements", To: "CTL-1"},
				entity.RelationOptions{})
			if !errors.Is(err, entitymanager.ErrRelationFaceRequired) {
				t.Fatalf("CreateRelation err = %v, want ErrRelationFaceRequired", err)
			}
		})
	}
}

// Deleting a target cascades its incoming identity edge from a faced source,
// and that edge's delete is authorized on every face of its source.
func TestDelete_CascadeIdentityEdgeFromFacedSourceNeedsEveryFace(t *testing.T) {
	for _, b := range concBackends {
		t.Run(b.name, func(t *testing.T) {
			for _, tc := range []struct {
				user  string
				allow bool
			}{{"bare", false}, {"drafter", false}, {"editor", true}} {
				t.Run(tc.user, func(t *testing.T) {
					mgr, st := newD4Manager(t, b)
					_, err := mgr.DeleteEntity(entitymanager.BindAs(asUser(tc.user), t, mgr), "CTL-1", true)
					if tc.allow && err != nil {
						t.Fatalf("DeleteEntity: %v", err)
					}
					if tc.allow {
						return
					}
					if !errors.Is(err, acl.ErrForbidden) {
						t.Fatalf("DeleteEntity err = %v, want ErrForbidden", err)
					}
					if _, gErr := st.GetEntity(context.Background(), entity.Ref{ID: "CTL-1"}); gErr != nil {
						t.Errorf("CTL-1 after a denied delete: %v", gErr)
					}
				})
			}
		})
	}
}
