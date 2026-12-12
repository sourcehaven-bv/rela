package acl

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

// byTypeFixture seeds n policies alice reviews, n contracts she owns, n
// notes she reads through a global role, and one secret type she has no
// grant on. It returns the ids by type, a counting store and a Declarative
// over it.
func byTypeFixture(t *testing.T, n int) (map[string][]string, *storetest.Counting, *Declarative) {
	t.Helper()
	return byTypeFixtureOver(t, n, func(c *storetest.Counting) FaceMatcher { return c })
}

// byTypeFixtureOver is byTypeFixture with the Declarative's face matcher
// built from the counting store by fm.
func byTypeFixtureOver(
	t *testing.T, n int, fm func(*storetest.Counting) FaceMatcher,
) (map[string][]string, *storetest.Counting, *Declarative) {
	t.Helper()
	ctx := context.Background()
	base := memstore.New()
	mustCreate := func(e *entity.Entity) {
		t.Helper()
		if err := base.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	relate := func(from, typ, to string) {
		t.Helper()
		if _, err := base.CreateRelation(ctx, entity.RelationKey{From: from, Type: typ, To: to}, nil); err != nil {
			t.Fatal(err)
		}
	}
	mustCreate(&entity.Entity{ID: "alice", Type: "user"})
	ids := map[string][]string{}
	for i := range n {
		pol := fmt.Sprintf("POL-%03d", i)
		mustCreate(&entity.Entity{ID: pol, Type: "policy", Face: "draft"})
		mustCreate(&entity.Entity{ID: pol, Type: "policy", Face: "published"})
		con := fmt.Sprintf("CON-%03d", i)
		mustCreate(&entity.Entity{ID: con, Type: "contract"})
		note := fmt.Sprintf("NOTE-%03d", i)
		mustCreate(&entity.Entity{ID: note, Type: "note"})
		sec := fmt.Sprintf("SEC-%03d", i)
		mustCreate(&entity.Entity{ID: sec, Type: "secret"})
		if i%2 == 0 {
			relate("alice", "reviews", pol)
			relate("alice", "owns", con)
		}
		ids["policy"] = append(ids["policy"], pol)
		ids["contract"] = append(ids["contract"], con)
		ids["note"] = append(ids["note"], note)
		ids["secret"] = append(ids["secret"], sec)
	}
	st := storetest.NewCounting(base)
	d, err := NewDeclarative(&Policy{
		Roles: map[string]RoleDef{
			"reviewer": {Read: []string{"policy@published"}},
			"owner":    {Read: []string{"contract"}},
			"reader":   {Read: []string{"note"}},
		},
		Assignments: map[string]string{"alice": "reader"},
		RoleRelations: map[string]RoleRelationDef{
			"reviews": {Confers: "reviewer"},
			"owns":    {Confers: "owner"},
		},
	}, aclstore.MustNewGraph(base), fm(st))
	if err != nil {
		t.Fatal(err)
	}
	return ids, st, d
}

// ReadableFacesByType answers every type exactly as ReadableFacesMany does,
// in ONE store call for all the row-dependent types together, whatever the
// number of ids.
func TestReadableFacesByType_OneCallForEveryType(t *testing.T) {
	for _, n := range []int{10, 50} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			ctx := context.Background()
			ids, st, d := byTypeFixture(t, n)
			req, err := d.ForIdentity(identityFor(ctx, t, d, principal.Principal{User: "alice", Tool: principal.ToolDataEntry}))
			if err != nil {
				t.Fatal(err)
			}
			ctx = WithRequest(principal.With(ctx, principal.Principal{User: "alice", Tool: principal.ToolDataEntry}), req)

			st.Reset()
			got, err := d.ReadableFacesByType(ctx, ids)
			if err != nil {
				t.Fatal(err)
			}
			if calls := st.Calls(); calls["MatchingFacesBatch"] != 1 || st.Reads() != 1 {
				t.Errorf("store reads = %s, want exactly one MatchingFacesBatch", st)
			}
			if len(got) != len(ids) {
				t.Fatalf("got %d types, want %d", len(got), len(ids))
			}
			for typ, typeIDs := range ids {
				want, err := req.ReadableFacesMany(ctx, typ, typeIDs)
				if err != nil {
					t.Fatal(err)
				}
				for _, id := range typeIDs {
					w, g := want.For(id), got[typ].For(id)
					if w.All() != g.All() || fmt.Sprint(w.Faces()) != fmt.Sprint(g.Faces()) {
						t.Errorf("%s %s: by type %v/%v, many %v/%v", typ, id, g.All(), g.Faces(), w.All(), w.Faces())
					}
				}
			}
			if v := got["policy"].For("POL-000"); !v.Contains("published") || v.Contains("draft") {
				t.Errorf("POL-000: %v, want published only", v.Faces())
			}
			if !got["policy"].For("POL-001").None() || !got["contract"].For("CON-001").None() {
				t.Error("an unconferred row must read nothing")
			}
			if !got["note"].For("NOTE-001").All() || !got["secret"].For("SEC-000").None() {
				t.Error("a global grant reads every face; no grant reads none")
			}
		})
	}
}

// Without a Request on ctx the batch fails closed, like PermitsReadFace.
func TestReadableFacesByType_NoRequestFailsClosed(t *testing.T) {
	ids, st, d := byTypeFixture(t, 2)
	got, err := d.ReadableFacesByType(context.Background(), ids)
	if !errors.Is(err, ErrNoIdentity) || got != nil {
		t.Fatalf("got %v, %v; want ErrNoIdentity", got, err)
	}
	if st.Reads() != 0 {
		t.Errorf("store reads = %s, want none", st)
	}
}

// An empty request asks the store nothing.
func TestReadableFacesByType_Empty(t *testing.T) {
	ctx := context.Background()
	_, st, d := byTypeFixture(t, 1)
	req, err := d.ForIdentity(identityFor(ctx, t, d, principal.Principal{User: "alice", Tool: principal.ToolDataEntry}))
	if err != nil {
		t.Fatal(err)
	}
	st.Reset()
	got, err := ReadableFacesByType(ctx, req, nil)
	if err != nil || len(got) != 0 || st.Reads() != 0 {
		t.Fatalf("got %v, %v, reads %s; want empty and no reads", got, err, st)
	}
}

// failingBatch is a face matcher whose batch call always fails.
type failingBatch struct{ *storetest.Counting }

var errBatch = errors.New("acltest: batch failed")

func (failingBatch) MatchingFacesBatch(context.Context, []store.FaceProbe) ([]map[string][]entity.Face, error) {
	return nil, errBatch
}

// A failed batch loses only the types that needed it: the result still
// holds the types whose verdict is fixed, next to the error.
func TestReadableFacesByType_FailedBatchKeepsFixedTypes(t *testing.T) {
	ctx := context.Background()
	ids, _, d := byTypeFixtureOver(t, 2, func(c *storetest.Counting) FaceMatcher { return failingBatch{c} })
	p := principal.Principal{User: "alice", Tool: principal.ToolDataEntry}
	req, err := d.ForIdentity(identityFor(ctx, t, d, p))
	if err != nil {
		t.Fatal(err)
	}
	ctx = WithRequest(principal.With(ctx, p), req)
	got, err := d.ReadableFacesByType(ctx, ids)
	if !errors.Is(err, errBatch) {
		t.Fatalf("err = %v, want errBatch", err)
	}
	if _, ok := got["policy"]; ok {
		t.Error("policy needed the failed batch, so it must be unanswered")
	}
	if _, ok := got["contract"]; ok {
		t.Error("contract needed the failed batch, so it must be unanswered")
	}
	if !got["note"].For("NOTE-000").All() || !got["secret"].For("SEC-000").None() {
		t.Errorf("fixed verdicts lost: note %v, secret %v", got["note"].For("NOTE-000"), got["secret"].For("SEC-000"))
	}
}
