package visibility_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/rollup"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// reachMeta is an initiative that contains projects, which have tasks, which
// have subtasks.
const reachMeta = `version: "1.0"
entities:
  initiative: {label: Initiative, id_prefix: "INI-", properties: {status: {type: string}}}
  project: {label: Project, id_prefix: "PRJ-", properties: {status: {type: string}}}
  task: {label: Task, id_prefix: "TSK-", properties: {status: {type: string}}}
relations:
  contains: {label: contains, from: [initiative], to: [project]}
  has-task: {label: has task, from: [project], to: [task]}
  subtask: {label: subtask, from: [task], to: [task]}
`

// reachWalk resolves along from an initiative as an entity page tab does.
func reachWalk(t *testing.T, depth int, along ...string) *rollup.Along {
	t.Helper()
	meta, err := metamodel.Parse([]byte(reachMeta))
	if err != nil {
		t.Fatal(err)
	}
	steps, _, problems := metamodel.ResolveAlong(meta, "initiative", along, metamodel.AlongRules{FanOut: true})
	if problems != nil {
		t.Fatal(problems)
	}
	return &rollup.Along{Segments: steps, MaxDepth: depth}
}

type reachStore struct {
	*storetest.Counting
	t *testing.T
}

func newReachStore(t *testing.T) reachStore {
	t.Helper()
	return reachStore{Counting: storetest.NewCounting(memstore.New()), t: t}
}

func (s reachStore) mk(typ, status string, ids ...string) {
	for _, id := range ids {
		e := entity.New(id, typ)
		e.Properties["status"] = status
		if err := s.CreateEntity(context.Background(), e); err != nil {
			s.t.Fatal(err)
		}
	}
}

func (s reachStore) rel(from, typ string, to ...string) {
	for _, id := range to {
		if _, err := s.CreateRelation(context.Background(), entity.RelationKey{From: from, Type: typ, To: id}, nil); err != nil {
			s.t.Fatal(err)
		}
	}
}

// seedReach: INI-1 contains PRJ-1 (open) and PRJ-2 (secret). PRJ-1 has
// TSK-1 and TSK-2; TSK-2 -> TSK-3 -> TSK-4 -> TSK-2 is a subtask cycle.
// PRJ-2 has TSK-5. INI-2 contains PRJ-3 with TSK-6.
func seedReach(s reachStore) {
	s.mk("initiative", "open", "INI-1", "INI-2")
	s.mk("project", "open", "PRJ-1", "PRJ-3")
	s.mk("project", "secret", "PRJ-2")
	s.mk("task", "open", "TSK-1", "TSK-2", "TSK-3", "TSK-4", "TSK-5", "TSK-6")
	s.rel("INI-1", "contains", "PRJ-1", "PRJ-2")
	s.rel("INI-2", "contains", "PRJ-3")
	s.rel("PRJ-1", "has-task", "TSK-1", "TSK-2")
	s.rel("PRJ-2", "has-task", "TSK-5")
	s.rel("PRJ-3", "has-task", "TSK-6")
	s.rel("TSK-2", "subtask", "TSK-3")
	s.rel("TSK-3", "subtask", "TSK-4")
	s.rel("TSK-4", "subtask", "TSK-2")
}

// gateFor reads every type, but only the projects whose status is not
// secret when hideSecret is set, and nothing of the denied types.
func gateFor(hideSecret bool, denied ...string) visibility.ReadQueryProvider {
	return visibility.ReadQueryFunc(func(_ context.Context, typ string) (acl.ReadQueryResult, error) {
		switch {
		case slices.Contains(denied, typ):
			return acl.ReadQueryResult{DenyAll: true}, nil
		case hideSecret && typ == "project":
			return acl.ReadQueryResult{Query: &store.GraphQuery{Props: []store.PropPredicate{
				{Property: "status", Op: store.PropEqual, Value: "open", Scalar: true},
			}}}, nil
		}
		return acl.ReadQueryResult{AllowAll: true}, nil
	})
}

func reach(
	t *testing.T, st store.Store, gate visibility.ReadQueryProvider, along *rollup.Along, rowCap int,
) ([]string, bool) {
	t.Helper()
	r, err := visibility.NewRollups(nil, st, gate, visibility.NopRedactor{})
	if err != nil {
		t.Fatal(err)
	}
	ids, over, err := r.WithRowCap(rowCap).Reach(
		context.Background(), along.Segments, along.MaxDepth, "INI-1", "task", store.TrivialScope())
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(ids)
	return ids, over
}

func TestRollups_Reach(t *testing.T) {
	t.Parallel()
	full := []string{"contains", "has-task", "subtask*"}
	for _, tc := range []struct {
		name   string
		along  []string
		depth  int
		gate   visibility.ReadQueryProvider
		rowCap int
		want   []string
		over   bool
	}{
		{"every descendant, each once despite the cycle", full, 10, gateFor(false), 0,
			[]string{"TSK-1", "TSK-2", "TSK-3", "TSK-4", "TSK-5"}, false},
		{"depth caps the hops", full, 3, gateFor(false), 0,
			[]string{"TSK-1", "TSK-2", "TSK-3", "TSK-5"}, false},
		{"no repeat stops at the chain's end", full[:2], 2, gateFor(false), 0,
			[]string{"TSK-1", "TSK-2", "TSK-5"}, false},
		{"a hidden project hides every task below it", full, 10, gateFor(true), 0,
			[]string{"TSK-1", "TSK-2", "TSK-3", "TSK-4"}, false},
		{"an unreadable intermediate type stops the walk", full, 10, gateFor(false, "project"), 0, nil, false},
		{"an unreadable row type reaches nothing", full, 10, gateFor(false, "task"), 0, nil, false},
		{"over the row cap is no answer, never a truncated one", full, 10, gateFor(false), 3, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			st := newReachStore(t)
			seedReach(st)
			got, over := reach(t, st, tc.gate, reachWalk(t, tc.depth, tc.along...), tc.rowCap)
			if !slices.Equal(got, tc.want) || over != tc.over {
				t.Errorf("reach = %v over %t, want %v over %t", got, over, tc.want, tc.over)
			}
		})
	}
}

// TestRollups_ReachBudget pins the cost of a walk scope: the same store
// calls whether the anchor reaches 10 or 50 tasks, and the same calls and
// rows over a store padded with 100 or 1,000 initiatives, projects and
// tasks the walk does not reach, linked by the relations it reads.
func TestRollups_ReachBudget(t *testing.T) {
	t.Parallel()
	along := reachWalk(t, 4, "contains", "has-task", "subtask*")
	measure := func(t *testing.T, tasks, pad int) (storetest.Cost, string) {
		t.Helper()
		st := newReachStore(t)
		st.mk("initiative", "open", "INI-1")
		st.mk("project", "open", "PRJ-1")
		st.rel("INI-1", "contains", "PRJ-1")
		for i := range tasks {
			id, sub := fmt.Sprintf("TSK-%d", i), fmt.Sprintf("TSK-S%d", i)
			st.mk("task", "open", id, sub)
			st.rel("PRJ-1", "has-task", id)
			st.rel(id, "subtask", sub)
		}
		for i := range pad {
			ini, prj, tsk := fmt.Sprintf("INI-P%d", i), fmt.Sprintf("PRJ-P%d", i), fmt.Sprintf("TSK-P%d", i)
			st.mk("initiative", "open", ini)
			st.mk("project", "open", prj)
			st.mk("task", "open", tsk)
			st.rel(ini, "contains", prj)
			st.rel(prj, "has-task", tsk)
			st.rel(tsk, "subtask", fmt.Sprintf("TSK-P%d", (i+1)%pad))
		}
		st.Reset()
		got, _ := reach(t, st, gateFor(true), along, 0)
		if len(got) != 2*tasks {
			t.Fatalf("reached %d tasks, want %d", len(got), 2*tasks)
		}
		return st.Cost(), st.String()
	}
	small, smallDetail := measure(t, 10, 0)
	large, largeDetail := measure(t, 50, 0)
	if small.Calls != large.Calls {
		t.Errorf("calls grow with the rows: %d at 10, %d at 50 (%s | %s)",
			small.Calls, large.Calls, smallDetail, largeDetail)
	}
	storetest.AssertScaleFree(t, func(n int) (storetest.Cost, string) { return measure(t, 10, n) })
}
