package acl

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// BUG-SBHCMLD: a global role scoped to one face must not hide a face that a
// role conferred by an edge grants, because grants add up (DEC-RG878). The
// conferred grant still reaches only the rows its edge reaches.
func TestReadQuery_GlobalFaceGrantKeepsConferredFaces(t *testing.T) {
	ctx := context.Background()
	st := memstore.New()
	for _, e := range []*entity.Entity{
		{ID: "POL-1", Type: "policy", Face: "draft"},
		{ID: "POL-1", Type: "policy", Face: "published"},
		{ID: "POL-2", Type: "policy", Face: "draft"},
		{ID: "POL-2", Type: "policy", Face: "published"},
		{ID: "bob", Type: "user"},
	} {
		if err := st.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.CreateRelation(ctx, entity.RelationKey{From: "bob", Type: "owns", To: "POL-1"}, nil); err != nil {
		t.Fatal(err)
	}
	d, err := NewDeclarative(&Policy{
		Roles: map[string]RoleDef{
			"reader":   {Read: []string{"policy@published"}},
			"author":   {Read: []string{"policy"}},
			"reviewer": {Read: []string{"policy@published"}},
		},
		Assignments:   map[string]string{"bob": "reader"},
		RoleRelations: map[string]RoleRelationDef{"owns": {Confers: "author"}, "reviews": {Confers: "reviewer"}},
	}, aclstore.MustNewGraph(st), st)
	if err != nil {
		t.Fatal(err)
	}
	req, err := d.ForIdentity(identityFor(ctx, t, d, principal.Principal{User: "bob", Tool: principal.ToolDataEntry}))
	if err != nil {
		t.Fatal(err)
	}
	rq := req.ReadQuery(ctx, "policy")
	if rq.Query == nil {
		t.Fatalf("ReadQuery = %+v; want a query that consults the owns edge", rq)
	}
	for _, tc := range []struct {
		id   string
		face entity.Face
		want bool
	}{
		{"POL-1", "draft", true},
		{"POL-1", "published", true},
		{"POL-2", "draft", false},
		{"POL-2", "published", true},
	} {
		t.Run(tc.id+"@"+tc.face.String(), func(t *testing.T) {
			got, err := req.PermitsReadFace(ctx, "policy", tc.id, tc.face)
			if err != nil || got != tc.want {
				t.Errorf("PermitsReadFace = %v, %v; want %v", got, err, tc.want)
			}
			q := *rq.Query
			q.FaceIn = rq.Faces
			q.Faces = store.InWorld(store.NewWorldScope(map[string]store.TypeResolution{
				"policy": {Chain: []entity.Face{tc.face}, Fallback: store.FallbackExclude},
			}))
			m, err := store.MatchingIDs(ctx, st, q, []string{tc.id})
			if err != nil || m[tc.id] != tc.want {
				t.Errorf("list path = %v, %v; want %v", m[tc.id], err, tc.want)
			}
		})
	}
}

// The shape readQuery picks for a face-scoped global grant: the AllowAll
// shortcut while conferred roles add no face, otherwise a Query that still
// reports the global faces through ReadsEveryRow and that a traversal hop
// refuses rather than folding.
func TestReadQuery_GlobalFaceGrantShapes(t *testing.T) {
	ctx := context.Background()
	st := memstore.New()
	if err := st.CreateEntity(ctx, &entity.Entity{ID: "bob", Type: "user"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		conferred   []string
		wantAllow   bool
		wantFaces   []entity.Face
		wantEveryRo []entity.Face
	}{
		{"conferred adds no face", []string{"policy@published"}, true, []entity.Face{"published"},
			[]entity.Face{"published"}},
		{"conferred adds a face", []string{"policy@draft"}, false, []entity.Face{"draft", "published"},
			[]entity.Face{"published"}},
		{"conferred reads every face", []string{"policy"}, false, nil, []entity.Face{"published"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := NewDeclarative(&Policy{
				Roles: map[string]RoleDef{
					"reader": {Read: []string{"policy@published"}},
					"author": {Read: tc.conferred},
				},
				Assignments:   map[string]string{"bob": "reader"},
				RoleRelations: map[string]RoleRelationDef{"owns": {Confers: "author"}},
			}, aclstore.MustNewGraph(st), st)
			if err != nil {
				t.Fatal(err)
			}
			req, err := d.ForIdentity(identityFor(ctx, t, d, principal.Principal{User: "bob", Tool: principal.ToolDataEntry}))
			if err != nil {
				t.Fatal(err)
			}
			rq := req.ReadQuery(ctx, "policy")
			if rq.AllowAll != tc.wantAllow || (rq.Query == nil) == !tc.wantAllow {
				t.Fatalf("ReadQuery = %+v; want AllowAll=%v", rq, tc.wantAllow)
			}
			if !slices.Equal(store.SortedFaces(rq.Faces), tc.wantFaces) {
				t.Errorf("Faces = %v, want %v", rq.Faces, tc.wantFaces)
			}
			for _, f := range []entity.Face{"draft", "published"} {
				if got, want := rq.ReadsEveryRow(f), slices.Contains(tc.wantEveryRo, f); got != want {
					t.Errorf("ReadsEveryRow(%s) = %v, want %v", f, got, want)
				}
			}
			if _, err := foldHop(TraversalHop{EntityType: "policy"}, rq); !errors.Is(err, ErrTraversalUnsupported) {
				t.Errorf("foldHop = %v; want ErrTraversalUnsupported", err)
			}
			if !rq.namedFacesOnSomeRow() {
				t.Error("namedFacesOnSomeRow = false; an outgoing traversal from policy must be refused")
			}
		})
	}
}
