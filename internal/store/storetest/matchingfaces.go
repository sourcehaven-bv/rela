package storetest

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// RunMatchingFacesTests pins [store.GraphQueryer.MatchingFaces], the per-face
// row verdict the ACL read gate runs (acl.Request.ReadableFacesMany). The
// gate asks it under AllFaces with the grant's face allowlist, so a backend
// that answered per id instead of per face row, or dropped a branch's face
// set, would widen or narrow every bare-id read at once.
//
// [store.GraphQueryer.MatchingFacesBatch] must answer each probe exactly as
// MatchingFaces does, aligned with the probes: two probes over the same ids
// with different gates lend each other no match, a probe of another type
// matches no id of this one, and hundreds of probes still answer in order.
func RunMatchingFacesTests(t *testing.T, f Factory) {
	face := func(t *testing.T, v string) entity.Face {
		t.Helper()
		p, err := entity.ParseFace(v)
		require.NoError(t, err)
		return p
	}
	seed := func(t *testing.T, s store.Store, id, typ, fc string) {
		t.Helper()
		e := entity.New(id, typ)
		if fc != "" {
			e.Face = face(t, fc)
		}
		e.SetString("title", id+" "+fc)
		require.NoError(t, s.CreateEntity(ctx(), e))
	}
	relate := func(t *testing.T, s store.Store, from, typ, to string) {
		t.Helper()
		_, err := s.CreateRelation(ctx(), entity.RelationKey{From: from, Type: typ, To: to}, nil)
		require.NoError(t, err)
	}

	t.Run("AllFacesReturnsEveryMatchingFaceSorted", func(t *testing.T) {
		s := f(t)
		seed(t, s, "P-1", "page", "published")
		seed(t, s, "P-1", "page", "draft")
		seed(t, s, "P-2", "page", "draft")
		seed(t, s, "N-1", "note", "")

		q := store.GraphQuery{EntityType: "page", Faces: store.AllFaces()}
		got, err := s.MatchingFaces(ctx(), q, []string{"P-1", "P-2", "P-9", "N-1"})
		require.NoError(t, err)
		assert.Equal(t, map[string][]entity.Face{
			"P-1": {face(t, "draft"), face(t, "published")},
			"P-2": {face(t, "draft")},
		}, got, "an absent id is no match; another type's id is no match")

		empty, err := s.MatchingFaces(ctx(), q, nil)
		require.NoError(t, err)
		assert.Empty(t, empty)

		q.FaceIn = []entity.Face{face(t, "published")}
		got, err = s.MatchingFaces(ctx(), q, []string{"P-1", "P-2"})
		require.NoError(t, err)
		assert.Equal(t, map[string][]entity.Face{"P-1": {face(t, "published")}}, got,
			"FaceIn trims the faces; P-2 has no published face")
	})

	t.Run("InWorldReturnsOnlyThePrime", func(t *testing.T) {
		s := f(t)
		seed(t, s, "P-1", "page", "published")
		seed(t, s, "P-1", "page", "draft")
		world := store.NewWorldScope(map[string]store.TypeResolution{
			"page": {Chain: []entity.Face{face(t, "draft"), face(t, "published")}, Fallback: store.FallbackExclude},
		})
		got, err := s.MatchingFaces(ctx(), store.GraphQuery{EntityType: "page", Faces: store.InWorld(world)},
			[]string{"P-1"})
		require.NoError(t, err)
		assert.Equal(t, map[string][]entity.Face{"P-1": {face(t, "draft")}}, got)
	})

	// S-11: a conferred role grants faces per relation (store.GraphQuery.Any).
	// Under AllFaces each face row is judged by the branches that reach it,
	// so the owner's draft grant is not laundered onto the published face
	// through the reviewer's edge, or the other way round.
	t.Run("AnyBranchFacesPerRowUnderAllFaces", func(t *testing.T) {
		s := f(t)
		seed(t, s, "P-1", "page", "draft")
		seed(t, s, "P-1", "page", "published")
		for _, u := range []string{"U-owner", "U-reviewer", "U-both", "U-none"} {
			seed(t, s, u, "user", "")
		}
		relate(t, s, "U-owner", "owns", "P-1")
		relate(t, s, "U-reviewer", "reviews", "P-1")
		relate(t, s, "U-both", "owns", "P-1")
		relate(t, s, "U-both", "reviews", "P-1")

		draft, published := entity.Face("draft"), entity.Face("published")
		for _, tc := range []struct {
			who  string
			want []entity.Face
		}{
			{"U-owner", []entity.Face{draft}},
			{"U-reviewer", []entity.Face{published}},
			{"U-both", []entity.Face{draft, published}},
			{"U-none", nil},
		} {
			t.Run(tc.who, func(t *testing.T) {
				q := store.GraphQuery{
					EntityType: "page",
					Faces:      store.AllFaces(),
					Any: []store.GraphBranch{
						{HasInbound: &store.RelationPredicate{Endpoints: []string{tc.who}, OfTypes: []string{"owns"}},
							FaceIn: []entity.Face{draft}},
						{HasInbound: &store.RelationPredicate{Endpoints: []string{tc.who}, OfTypes: []string{"reviews"}},
							FaceIn: []entity.Face{published}},
					},
				}
				got, err := s.MatchingFaces(ctx(), q, []string{"P-1"})
				require.NoError(t, err)
				assert.Equal(t, tc.want, got["P-1"])

				// The type-level allowlist composes with the branches.
				q.FaceIn = []entity.Face{published}
				got, err = s.MatchingFaces(ctx(), q, []string{"P-1"})
				require.NoError(t, err)
				var want []entity.Face
				if len(tc.want) > 0 && tc.want[len(tc.want)-1] == published {
					want = []entity.Face{published}
				}
				assert.Equal(t, want, got["P-1"], "FaceIn AND the branch face set")
			})
		}
	})

	t.Run("AnyBranchPropsPerFaceRow", func(t *testing.T) { testBranchPropsPerFaceRow(t, f) })

	t.Run("BatchAnswersEachProbeLikeMatchingFaces", func(t *testing.T) {
		s := f(t)
		seed(t, s, "P-1", "page", "draft")
		seed(t, s, "P-1", "page", "published")
		seed(t, s, "P-2", "page", "draft")
		seed(t, s, "N-1", "note", "")
		seed(t, s, "U-owner", "user", "")
		seed(t, s, "U-reviewer", "user", "")
		relate(t, s, "U-owner", "owns", "P-1")
		relate(t, s, "U-reviewer", "reviews", "P-2")

		draft := face(t, "draft")
		gate := func(who, rel string) store.GraphQuery {
			return store.GraphQuery{
				EntityType: "page",
				Faces:      store.AllFaces(),
				FaceIn:     []entity.Face{draft},
				HasInbound: &store.RelationPredicate{Endpoints: []string{who}, OfTypes: []string{rel}},
			}
		}
		probes := []store.FaceProbe{
			{Query: gate("U-owner", "owns"), IDs: []string{"P-1", "P-2", "N-1"}},
			{Query: gate("U-reviewer", "reviews"), IDs: []string{"P-1", "P-2", "N-1"}},
			{Query: store.GraphQuery{EntityType: "note", Faces: store.AllFaces()}, IDs: []string{"P-1", "N-1"}},
			{Query: gate("U-owner", "owns"), IDs: nil},
		}
		got, err := s.MatchingFacesBatch(ctx(), probes)
		require.NoError(t, err)
		require.Len(t, got, len(probes))
		for i, p := range probes {
			want, mErr := s.MatchingFaces(ctx(), p.Query, p.IDs)
			require.NoError(t, mErr)
			assert.Equal(t, want, got[i], "probe %d", i)
		}
		assert.Equal(t, map[string][]entity.Face{"P-1": {draft}}, got[0])
		assert.Equal(t, map[string][]entity.Face{"P-2": {draft}}, got[1])
		assert.Equal(t, map[string][]entity.Face{"N-1": {entity.ImplicitFace}}, got[2])
		assert.Empty(t, got[3])

		none, err := s.MatchingFacesBatch(ctx(), nil)
		require.NoError(t, err)
		assert.Empty(t, none)
	})

	t.Run("BatchOfManyProbes", func(t *testing.T) {
		s := f(t)
		seed(t, s, "U-1", "user", "")
		seed(t, s, "U-2", "user", "")
		const n = 300
		probes := make([]store.FaceProbe, n)
		for i := range n {
			id := fmt.Sprintf("P-%03d", i)
			seed(t, s, id, "page", "")
			owner := "U-1"
			if i%3 == 0 {
				owner = "U-2"
			}
			relate(t, s, owner, "owns", id)
			probes[i] = store.FaceProbe{
				Query: store.GraphQuery{
					EntityType: "page",
					Faces:      store.AllFaces(),
					HasInbound: &store.RelationPredicate{Endpoints: []string{"U-1"}, OfTypes: []string{"owns"}},
				},
				IDs: []string{id},
			}
		}
		got, err := s.MatchingFacesBatch(ctx(), probes)
		require.NoError(t, err)
		require.Len(t, got, n)
		for i := range n {
			id := fmt.Sprintf("P-%03d", i)
			if i%3 == 0 {
				assert.Empty(t, got[i], "probe %d: %s is owned by U-2", i, id)
				continue
			}
			assert.Equal(t, map[string][]entity.Face{id: {entity.ImplicitFace}}, got[i], "probe %d", i)
		}
	})
}

// testBranchPropsPerFaceRow pins that a branch's Props admit each face on its
// own values, before the world ranks: a private draft does not hide the
// published face.
func testBranchPropsPerFaceRow(t *testing.T, f Factory) {
	t.Helper()
	s := f(t)
	draft, published := entity.Face("draft"), entity.Face("published")
	for fc, privacy := range map[entity.Face]string{draft: "private", published: "everyone"} {
		e := entity.New("P-1", "page")
		e.Face = fc
		e.SetString("privacy", privacy)
		require.NoError(t, s.CreateEntity(ctx(), e))
	}
	q := store.GraphQuery{EntityType: "page", Faces: store.AllFaces(), Any: []store.GraphBranch{{
		Props: []store.PropPredicate{{Property: "privacy", Op: store.PropEqual, Value: "everyone", Scalar: true}},
	}}}
	got, err := s.MatchingFaces(ctx(), q, []string{"P-1"})
	require.NoError(t, err)
	assert.Equal(t, []entity.Face{published}, got["P-1"])

	q.Faces = store.InWorld(store.NewWorldScope(map[string]store.TypeResolution{
		"page": {Chain: []entity.Face{draft, published}, Fallback: store.FallbackExclude},
	}))
	got, err = s.MatchingFaces(ctx(), q, []string{"P-1"})
	require.NoError(t, err)
	assert.Equal(t, []entity.Face{published}, got["P-1"],
		"the world falls through to the face the branch admits")
}
