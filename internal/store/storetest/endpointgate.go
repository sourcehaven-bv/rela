package storetest

import (
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/graphquerynaive"
)

// RunEndpointGateTests pins [store.EndpointPredicate.Any], the read gate of a
// traversal's endpoint (TKT-ZG35Z05).
func RunEndpointGateTests(t *testing.T, f Factory) {
	t.Helper()
	t.Run("ReachesWhatAListShows", func(t *testing.T) { testEndpointGateReachesWhatAListShows(t, f) })
	t.Run("FilterBeforeRank", func(t *testing.T) { testEndpointGateFiltersBeforeRank(t, f) })
	t.Run("Shape", func(t *testing.T) { testEndpointGateShape(t, f) })
}

// testEndpointGateReachesWhatAListShows compares, for random gates, a gated
// traversal into "item" with one that names the ids a list with the same gate
// returns. The list is the independent oracle: what a reader reaches through
// an edge is what they see when they list the type.
func testEndpointGateReachesWhatAListShows(t *testing.T, f Factory) {
	t.Helper()
	s := f(t)
	seedGraphDiff(t, s)
	hits := 0
	for i := range 150 {
		rng := rand.New(rand.NewPCG(uint64(i), 0x2635))
		list := store.GraphQuery{
			EntityType: "item", Any: genGate(rng, true),
			Faces: genSelection(rng, []entity.Face{"", "draft", "published"}),
		}
		for range rng.IntN(2) {
			list.Props = append(list.Props, genProp(rng))
		}
		readable, err := drainEntities(s.GraphQuery(ctx(), list))
		require.NoError(t, err)
		ids := []string{"NOPE-1"}
		for _, e := range readable {
			ids = append(ids, e.ID)
		}
		hop := store.RelationPredicate{
			OfTypes: pickSome(rng, []string{"childOf", "owns", "implements"}, 2), Negate: rng.IntN(3) == 0,
		}
		gated, named := hop, hop
		gated.EndpointMatch = &store.EndpointPredicate{
			EntityType: "item", Any: list.Any, Props: list.Props, Faces: list.Faces,
		}
		named.Endpoints = ids
		named.EndpointMatch = &store.EndpointPredicate{EntityType: "item", Faces: store.AllFaces()}
		from := pick(rng, []string{"item", "group"})
		incoming := rng.IntN(2) == 0
		reach := func(p store.RelationPredicate) []string {
			es, qErr := drainEntities(s.GraphQuery(ctx(), store.GraphQuery{
				EntityType: from, Faces: store.AllFaces(), Related: []store.DirectedRelation{{Incoming: incoming, Pred: p}},
			}))
			require.NoError(t, qErr)
			return entityKeys(es)
		}
		want := reach(named)
		require.Equal(t, want, reach(gated), "gate %d from %s, incoming %v: %+v, readable %v", i, from, incoming, list, ids)
		if len(want) > 0 && !hop.Negate {
			hits++
		}
	}
	require.Greater(t, hits, 20, "too few gates admit anything to test")
}

// genGate draws the branches of a read gate that can sit on an endpoint: no
// inheritance, and with deep one level of a gate inside a gate, the shape a
// flow run's subject gives.
func genGate(rng *rand.Rand, deep bool) []store.GraphBranch {
	branches := make([]store.GraphBranch, rng.IntN(3)+1)
	for i := range branches {
		br := &branches[i]
		if rng.IntN(2) == 0 {
			br.FaceIn = pickSome(rng, []entity.Face{"", "draft", "published"}, 2)
		}
		if rng.IntN(3) == 0 {
			p := genRelation(rng, true)
			br.HasInbound = &p
		}
		if rng.IntN(3) == 0 {
			p := genRelation(rng, true)
			if deep {
				p.EndpointMatch = &store.EndpointPredicate{EntityType: pick(rng, []string{"item", "group"}), Any: genGate(rng, false)}
			}
			br.HasOutbound = &p
		}
		for range rng.IntN(3) {
			br.Props = append(br.Props, genProp(rng))
		}
	}
	return branches
}

// gatedHop draws a query of one traversal with a random gate on its endpoint,
// and the same query without the gate. It holds nothing else that could hide
// the gate's effect, and draws from its own stream, as [widenToEmpty] explains.
func gatedHop(rng *rand.Rand) (gated, open store.GraphQuery) {
	hop := genRelation(rng, true)
	m := &store.EndpointPredicate{
		EntityType: pick(rng, []string{"item", "group"}), Faces: genSelection(rng, []entity.Face{"", "draft", "published"}),
	}
	hop.Endpoints, hop.EndpointMatch = nil, m
	open = store.GraphQuery{
		EntityType: pick(rng, []string{"item", "group"}), Faces: store.AllFaces(),
		Related: []store.DirectedRelation{{Incoming: rng.IntN(2) == 0, Pred: hop}},
	}
	withGate := *m
	withGate.Any = genGate(rng, true)
	hop.EndpointMatch = &withGate
	gated = open
	gated.Related = []store.DirectedRelation{{Incoming: open.Related[0].Incoming, Pred: hop}}
	return gated, open
}

func faceCounts(faces map[string][]entity.Face) map[string]int {
	out := make(map[string]int, len(faces))
	for id, fs := range faces {
		out[id] = len(fs)
	}
	return out
}

// testEndpointGateFiltersBeforeRank pins the face an endpoint is read at: the
// one the world ranks first among those the gate admits, on which the
// traversal's own properties are then tested.
func testEndpointGateFiltersBeforeRank(t *testing.T, f Factory) {
	t.Helper()
	s := f(t)
	for face, status := range map[entity.Face]string{"draft": "open", "published": "closed"} {
		e := entity.New("DOC-1", "doc")
		e.Face, e.Properties = face, map[string]any{"status": status}
		require.NoError(t, s.CreateEntity(ctx(), e))
	}
	require.NoError(t, s.CreateEntity(ctx(), entity.New("TSK-1", "task")))
	_, err := s.CreateRelation(ctx(), entity.RelationKey{From: "TSK-1", Type: "about", To: "DOC-1"}, nil)
	require.NoError(t, err)

	status := func(v string) []store.PropPredicate {
		return []store.PropPredicate{{Property: "status", Op: store.PropEqual, Value: v}}
	}
	draftFirst := store.InWorld(store.NewWorldScope(map[string]store.TypeResolution{
		"doc": {Chain: []entity.Face{"draft", "published"}, Fallback: store.FallbackExclude},
	}))
	nobody := &store.RelationPredicate{Endpoints: []string{"USR-1"}, OfTypes: []string{"owns"}}
	tests := map[string]struct {
		faces store.FaceSelection
		gate  []store.GraphBranch
		props []store.PropPredicate
		want  bool
	}{
		"no gate reads the first face":         {draftFirst, nil, status("open"), true},
		"a hidden first face falls through":    {draftFirst, []store.GraphBranch{{FaceIn: []entity.Face{"published"}}}, status("closed"), true},
		"a hidden first face is not read":      {draftFirst, []store.GraphBranch{{FaceIn: []entity.Face{"published"}}}, status("open"), false},
		"a condition trims faces too":          {draftFirst, []store.GraphBranch{{Props: status("closed")}}, status("closed"), true},
		"a condition no face meets":            {draftFirst, []store.GraphBranch{{Props: status("gone")}}, nil, false},
		"branches do not pair up":              {draftFirst, []store.GraphBranch{{FaceIn: []entity.Face{"draft"}, Props: status("closed")}, {HasInbound: nobody}}, nil, false},
		"one branch admits, another does not":  {draftFirst, []store.GraphBranch{{HasInbound: nobody}, {FaceIn: []entity.Face{"published"}}}, nil, true},
		"every face, one admitted":             {store.AllFaces(), []store.GraphBranch{{FaceIn: []entity.Face{"published"}}}, status("open"), false},
		"a named face the gate does not admit": {store.AtFaces("draft"), []store.GraphBranch{{FaceIn: []entity.Face{"published"}}}, nil, false},
		"a named face the gate admits":         {store.AtFaces("published"), []store.GraphBranch{{FaceIn: []entity.Face{"published"}}}, nil, true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			for _, negate := range []bool{false, true} {
				q := store.GraphQuery{EntityType: "task", Faces: store.AllFaces(), Related: []store.DirectedRelation{{
					Pred: store.RelationPredicate{OfTypes: []string{"about"}, Negate: negate, EndpointMatch: &store.EndpointPredicate{
						EntityType: "doc", Faces: tc.faces, Any: tc.gate, Props: tc.props,
					}},
				}}}
				got, err := drainEntities(s.GraphQuery(ctx(), q))
				require.NoError(t, err)
				require.Equal(t, tc.want != negate, len(got) == 1, "negate %v", negate)
			}
		})
	}
}

// testEndpointGateShape pins the gates every backend refuses, and that the
// deepest chain it accepts still runs.
func testEndpointGateShape(t *testing.T, f Factory) {
	t.Helper()
	s := f(t)
	climb := &store.RelationPredicate{OfTypes: []string{"owns"}, EntityInheritThrough: []string{"partOf"}, EntityDepth: 2}
	for name, m := range map[string]*store.EndpointPredicate{
		"no branch":      {EntityType: "doc", Any: []store.GraphBranch{}},
		"no type":        {Any: []store.GraphBranch{{}}},
		"inheritance":    {EntityType: "doc", Any: []store.GraphBranch{{HasInbound: climb}}},
		"bad property":   {EntityType: "doc", Any: []store.GraphBranch{{Props: []store.PropPredicate{{Property: "a", Op: 99}}}}},
		"nested too far": gateChain(graphquerynaive.DepthCap),
	} {
		t.Run(name, func(t *testing.T) {
			require.Error(t, graphQueryErr(t, s, endpointQuery(m)))
		})
	}
	t.Run("deepest chain", func(t *testing.T) {
		doc := entity.New("DOC-1", "doc")
		doc.Face = "draft"
		require.NoError(t, s.CreateEntity(ctx(), doc))
		require.NoError(t, s.CreateEntity(ctx(), entity.New("TSK-1", "task")))
		for _, from := range []string{doc.ID, "TSK-1"} {
			_, err := s.CreateRelation(ctx(), entity.RelationKey{From: from, Type: "about", To: doc.ID}, nil)
			require.NoError(t, err)
		}
		got, err := drainEntities(s.GraphQuery(ctx(), endpointQuery(gateChain(graphquerynaive.DepthCap-1))))
		require.NoError(t, err)
		require.Len(t, got, 1)
	})
}

// gateChain is an endpoint whose gate holds hops more hops, each with a gate.
func gateChain(hops int) *store.EndpointPredicate {
	m := &store.EndpointPredicate{EntityType: "doc", Any: []store.GraphBranch{{FaceIn: []entity.Face{"draft"}}}}
	for range hops {
		m = &store.EndpointPredicate{EntityType: "doc", Any: []store.GraphBranch{
			{HasOutbound: &store.RelationPredicate{OfTypes: []string{"about"}, EndpointMatch: m}},
		}}
	}
	return m
}

func endpointQuery(m *store.EndpointPredicate) store.GraphQuery {
	return store.GraphQuery{EntityType: "task", Faces: store.AllFaces(), Related: []store.DirectedRelation{
		{Pred: store.RelationPredicate{OfTypes: []string{"about"}, EndpointMatch: m}},
	}}
}
