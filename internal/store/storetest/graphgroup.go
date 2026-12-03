package storetest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// RunGraphGroupTests pins [store.GraphGroupHeaders] to literal answers on a
// small board (TKT-DHT6IZS): group order, the absent and empty groups,
// counts beyond PerGroup, a counts-only read, truncation, two keys, a
// filtered query and the refusals. RunGraphDifferential compares the backends
// with graphquerynaive on random queries.
func RunGraphGroupTests(t *testing.T, f Factory) {
	seed := func(t *testing.T, s store.Store) {
		t.Helper()
		rows := []struct{ status, prio string }{
			{"done", "high"}, {"ready", "low"}, {"backlog", "high"}, {"ready", "high"},
			{"absent", "low"}, {"", "low"}, {"ready", "low"}, {"archived", "absent"},
		}
		for i, r := range rows {
			e := entity.New(fmt.Sprintf("T-%d", i), "ticket")
			if r.status != "absent" {
				e.SetString("status", r.status)
			}
			if r.prio != "absent" {
				e.SetString("prio", r.prio)
			}
			require.NoError(t, s.CreateEntity(ctx(), e))
		}
		require.NoError(t, s.CreateEntity(ctx(), entity.New("N-1", "note")))
	}
	world := store.InWorld(store.TrivialScope())
	flow := []string{"backlog", "ready", "done"}
	byStatus := []store.OrderSpec{{Property: "status", Values: flow}}

	cases := []struct {
		name string
		q    store.GraphQuery
		spec store.GroupSpec
		want string
	}{
		{
			name: "declared order, undeclared after, empty, absent last",
			q:    store.GraphQuery{EntityType: "ticket", Faces: world},
			spec: store.GroupSpec{By: byStatus, PerGroup: 2, MaxGroups: 10},
			want: "backlog=1[T-2] ready=3[T-1 T-3] done=1[T-0] =1[T-5] archived=1[T-7] -=1[T-4] truncated=false",
		},
		{
			name: "descending puts the absent group first",
			q:    store.GraphQuery{EntityType: "ticket", Faces: world},
			spec: store.GroupSpec{By: []store.OrderSpec{{Property: "status", Descending: true}}, PerGroup: 1, MaxGroups: 10},
			want: "-=1[T-4] ready=3[T-1] done=1[T-0] backlog=1[T-2] archived=1[T-7] =1[T-5] truncated=false",
		},
		{
			name: "rows follow the query order inside a group",
			q: store.GraphQuery{EntityType: "ticket", Faces: world,
				OrderBy: []store.OrderSpec{{Property: "prio"}}},
			spec: store.GroupSpec{By: byStatus, PerGroup: 3, MaxGroups: 2},
			want: "backlog=1[T-2] ready=3[T-3 T-1 T-6] truncated=true",
		},
		{
			name: "counts only",
			q:    store.GraphQuery{EntityType: "ticket", Faces: world},
			spec: store.GroupSpec{By: byStatus, PerGroup: 0, MaxGroups: 3},
			want: "backlog=1[] ready=3[] done=1[] truncated=true",
		},
		{
			name: "two keys",
			q:    store.GraphQuery{EntityType: "ticket", Faces: world},
			spec: store.GroupSpec{By: []store.OrderSpec{byStatus[0], {Property: "prio"}}, PerGroup: 5, MaxGroups: 4},
			want: "backlog,high=1[T-2] ready,high=1[T-3] ready,low=2[T-1 T-6] done,high=1[T-0] truncated=true",
		},
		{
			name: "a filter narrows the counts",
			q: store.GraphQuery{EntityType: "ticket", Faces: world,
				Props: []store.PropPredicate{{Property: "prio", Op: store.PropEqual, Value: "low", Scalar: true}}},
			spec: store.GroupSpec{By: byStatus, PerGroup: 5, MaxGroups: 10},
			want: "ready=2[T-1 T-6] =1[T-5] -=1[T-4] truncated=false",
		},
		{
			name: "no rows",
			q:    store.GraphQuery{EntityType: "missing", Faces: world},
			spec: store.GroupSpec{By: byStatus, PerGroup: 5, MaxGroups: 10},
			want: "truncated=false",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := f(t)
			seed(t, s)
			page, err := store.GraphGroupHeaders(ctx(), s, tc.q, tc.spec)
			require.NoError(t, err)
			require.Equal(t, tc.want, groupLiteral(page))
		})
	}

	refusals := map[string]struct {
		q    store.GraphQuery
		spec store.GroupSpec
	}{
		"no keys":        {store.GraphQuery{EntityType: "ticket", Faces: world}, store.GroupSpec{PerGroup: 1, MaxGroups: 1}},
		"too many keys":  {store.GraphQuery{EntityType: "ticket", Faces: world}, store.GroupSpec{By: make([]store.OrderSpec, 4), PerGroup: 1, MaxGroups: 1}},
		"empty key":      {store.GraphQuery{EntityType: "ticket", Faces: world}, store.GroupSpec{By: []store.OrderSpec{{}}, PerGroup: 1, MaxGroups: 1}},
		"per group high": {store.GraphQuery{EntityType: "ticket", Faces: world}, store.GroupSpec{By: byStatus, PerGroup: store.MaxPerGroup + 1, MaxGroups: 1}},
		"per group neg":  {store.GraphQuery{EntityType: "ticket", Faces: world}, store.GroupSpec{By: byStatus, PerGroup: -1, MaxGroups: 1}},
		"no groups":      {store.GraphQuery{EntityType: "ticket", Faces: world}, store.GroupSpec{By: byStatus, PerGroup: 1}},
		"limit":          {store.GraphQuery{EntityType: "ticket", Faces: world, Limit: 1}, store.GroupSpec{By: byStatus, PerGroup: 1, MaxGroups: 1}},
		"all faces":      {store.GraphQuery{EntityType: "ticket", Faces: store.AllFaces()}, store.GroupSpec{By: byStatus, PerGroup: 1, MaxGroups: 1}},
	}
	for name, r := range refusals {
		t.Run("refuses "+name, func(t *testing.T) {
			s := f(t)
			_, err := store.GraphGroupHeaders(ctx(), s, r.q, r.spec)
			require.ErrorIs(t, err, store.ErrInvalidQuery)
		})
	}
}

func groupLiteral(p store.GroupPage) string {
	var out strings.Builder
	for _, g := range p.Groups {
		key := make([]string, len(g.Key))
		for i, v := range g.Key {
			key[i] = "-"
			if v.Present {
				key[i] = v.Value
			}
		}
		ids := make([]string, len(g.Rows))
		for i, h := range g.Rows {
			ids[i] = h.ID
		}
		fmt.Fprintf(&out, "%s=%d[%s] ", strings.Join(key, ","), g.Total, strings.Join(ids, " "))
	}
	fmt.Fprintf(&out, "truncated=%v", p.Truncated)
	return out.String()
}
