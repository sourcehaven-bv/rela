package storetest

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// RunGraphQueryTests is the conformance suite for [store.GraphQueryer].
// Pins the contract every backend implementation must honor —
// regardless of whether it delegates to graphquerynaive or pushes the
// query into the underlying engine. New implementations get the same
// expectations for free.
//
// Each subtest seeds a small graph, runs a GraphQuery, and asserts on
// the (id-sorted) result set. The scenarios cover:
//
//   - direct inbound match (no transitive expansion)
//   - direct outbound match
//   - InheritThrough endpoint-side expansion (groups-shaped)
//   - EntityInheritThrough entity-side expansion (containment-shaped)
//   - both expansions composed
//   - OfTypes filter
//   - cycle / self-loop termination
//   - depth-cap truncation
//   - GraphCount returning (matched, total)
//
// Run via [RunAll] alongside the other conformance suites.
func RunGraphQueryTests(t *testing.T, f Factory) {
	t.Helper()

	t.Run("MutationSequence", func(t *testing.T) { runGraphSequence(t, f) })

	t.Run("PropKeyEqual", func(t *testing.T) { runKeyEqualTests(t, f) })

	t.Run("HasInbound_faced_subject_AllFaces", func(t *testing.T) {
		s := f(t)
		for _, r := range []struct {
			id   string
			face entity.Face
		}{{"TKT-1", "draft"}, {"TKT-1", "review"}, {"TKT-2", "draft"}, {"TKT-2", "review"}, {"TKT-3", "draft"}} {
			e := entity.New(r.id, "ticket")
			e.Face = r.face
			require.NoError(t, s.CreateEntity(ctx(), e), "create %s@%s", r.id, r.face)
		}
		seedGraphQueryEntities(t, s, "person", "alice")
		mustRel(t, s, "alice", "owns", "TKT-1")
		mustRel(t, s, "alice", "owns", "TKT-3")

		q := store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{OfTypes: []string{"owns"}},
			Faces:      store.AllFaces(),
		}
		faces, err := s.MatchingFaces(context.Background(), q, []string{"TKT-1", "TKT-2", "TKT-3"})
		require.NoError(t, err)
		require.Equal(t, map[string][]entity.Face{
			"TKT-1": {"draft", "review"},
			"TKT-3": {"draft"},
		}, faces)
	})

	t.Run("HasInbound_direct", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1", "TKT-2", "TKT-3")
		seedGraphQueryEntities(t, s, "person", "alice")
		mustRel(t, s, "alice", "owns", "TKT-1")
		mustRel(t, s, "alice", "owns", "TKT-3")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{
				Endpoints: []string{"alice"},
				OfTypes:   []string{"owns"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"TKT-1", "TKT-3"}, got)
	})

	// GraphBranch.HasOutbound gates a flow run by the subject it carries
	// (TKT-BC5G8RP): each branch is one subject type with its row gate in
	// the endpoint, OR-ed. A branch with both halves needs both.
	t.Run("Any_HasOutbound_branches", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "ticket", "TKT-1", map[string]any{"status": "open"})
		seedEntityWithProps(t, s, "ticket", "TKT-2", map[string]any{"status": "closed"})
		seedGraphQueryEntities(t, s, "feature", "FEAT-1")
		seedGraphQueryEntities(t, s, "person", "alice")
		seedGraphQueryEntities(t, s, entity.FlowRunType, "RUN-1", "RUN-2", "RUN-3", "RUN-4")
		mustRel(t, s, "RUN-1", entity.CarriesRelation, "TKT-1")
		mustRel(t, s, "RUN-2", entity.CarriesRelation, "FEAT-1")
		mustRel(t, s, "RUN-3", entity.CarriesRelation, "TKT-2")
		mustRel(t, s, "alice", "owns", "RUN-3")

		carries := func(typ string, props ...store.PropPredicate) *store.RelationPredicate {
			return &store.RelationPredicate{
				OfTypes:       []string{entity.CarriesRelation},
				EndpointMatch: &store.EndpointPredicate{EntityType: typ, Props: props},
			}
		}
		open := store.PropPredicate{Property: "status", Op: store.PropEqual, Value: "open"}

		either := store.GraphQuery{
			EntityType: entity.FlowRunType,
			Any: []store.GraphBranch{
				{HasOutbound: carries("ticket", open)},
				{HasOutbound: carries("feature")},
			},
			Faces: store.InWorld(store.TrivialScope()),
		}
		got := runGraphQuery(t, s, either)
		require.Equal(t, []string{"RUN-1", "RUN-2"}, got)

		// The row gate's per-id check and the count read the same branches.
		perID := either
		perID.Faces = store.AllFaces()
		faces, err := s.MatchingFaces(context.Background(), perID, []string{"RUN-1", "RUN-3", "RUN-4"})
		require.NoError(t, err)
		require.Equal(t, []string{"RUN-1"}, slices.Sorted(maps.Keys(faces)))
		matched, _, err := s.GraphCount(context.Background(), either)
		require.NoError(t, err)
		require.Equal(t, 2, matched)

		got = runGraphQuery(t, s, store.GraphQuery{
			EntityType: entity.FlowRunType,
			Any: []store.GraphBranch{{
				HasInbound:  &store.RelationPredicate{Endpoints: []string{"alice"}, OfTypes: []string{"owns"}},
				HasOutbound: carries("ticket"),
			}},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"RUN-3"}, got)
	})

	t.Run("Any_Props_branches", func(t *testing.T) { testBranchProps(t, f) })

	// The shape a role relation produces: the subject's row gate is an
	// inbound edge from the reader, nested in the `_carries` endpoint
	// (alice reads TKT-1 because she owns it, so she reads RUN-1).
	t.Run("HasOutbound_endpoint_with_nested_HasInbound", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1", "TKT-2")
		seedGraphQueryEntities(t, s, "feature", "FEAT-1")
		seedGraphQueryEntities(t, s, "person", "alice")
		seedGraphQueryEntities(t, s, entity.FlowRunType, "RUN-1", "RUN-2", "RUN-3")
		mustRel(t, s, "alice", "owns", "TKT-1")
		mustRel(t, s, "RUN-1", entity.CarriesRelation, "TKT-1")
		mustRel(t, s, "RUN-2", entity.CarriesRelation, "TKT-2")
		mustRel(t, s, "RUN-3", entity.CarriesRelation, "FEAT-1")

		owned := &store.RelationPredicate{
			OfTypes: []string{entity.CarriesRelation},
			EndpointMatch: &store.EndpointPredicate{
				EntityType: "ticket",
				HasInbound: &store.RelationPredicate{Endpoints: []string{"alice"}, OfTypes: []string{"owns"}},
			},
		}
		single := store.GraphQuery{
			EntityType: entity.FlowRunType, HasOutbound: owned, Faces: store.InWorld(store.TrivialScope()),
		}
		require.Equal(t, []string{"RUN-1"}, runGraphQuery(t, s, single))

		either := store.GraphQuery{
			EntityType: entity.FlowRunType,
			Any: []store.GraphBranch{
				{HasOutbound: owned},
				{HasOutbound: &store.RelationPredicate{
					OfTypes:       []string{entity.CarriesRelation},
					EndpointMatch: &store.EndpointPredicate{EntityType: "feature"},
				}},
			},
			Faces: store.InWorld(store.TrivialScope()),
		}
		require.Equal(t, []string{"RUN-1", "RUN-3"}, runGraphQuery(t, s, either))

		perID := either
		perID.Faces = store.AllFaces()
		faces, err := s.MatchingFaces(context.Background(), perID, []string{"RUN-1", "RUN-2", "RUN-3"})
		require.NoError(t, err)
		require.Equal(t, []string{"RUN-1", "RUN-3"}, slices.Sorted(maps.Keys(faces)))
		matched, _, err := s.GraphCount(context.Background(), either)
		require.NoError(t, err)
		require.Equal(t, 2, matched)
	})

	t.Run("Props_equality", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "task", "T-1", map[string]any{"status": "doing"})
		seedEntityWithProps(t, s, "task", "T-2", map[string]any{"status": "todo"})
		seedEntityWithProps(t, s, "task", "T-3", map[string]any{"status": "doing"})

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "task",
			Props: []store.PropPredicate{
				{Property: "status", Op: store.PropEqual, Value: "doing"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"T-1", "T-3"}, got)
	})

	t.Run("Props_multiple_are_ANDed", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "task", "T-1", map[string]any{"status": "doing", "effort": "xs"})
		seedEntityWithProps(t, s, "task", "T-2", map[string]any{"status": "doing", "effort": "l"})
		seedEntityWithProps(t, s, "task", "T-3", map[string]any{"status": "todo", "effort": "xs"})

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "task",
			Props: []store.PropPredicate{
				{Property: "status", Op: store.PropEqual, Value: "doing"},
				{Property: "effort", Op: store.PropEqual, Value: "xs"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"T-1"}, got)
	})

	// Absent and present-but-empty MUST behave identically — the
	// emptiness contract from internal/propmatch, which internal/filter
	// shares. A backend that distinguishes them (e.g. jsonb `key missing`
	// vs `key: null`) fails here, which is the point.
	t.Run("Props_empty_matches_absent_and_blank", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "client", "C-absent", nil)
		seedEntityWithProps(t, s, "client", "C-blank", map[string]any{"billing_email": ""})
		seedEntityWithProps(t, s, "client", "C-set", map[string]any{"billing_email": "a@b.c"})

		isEmpty := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "client",
			Props: []store.PropPredicate{
				{Property: "billing_email", Op: store.PropEqual},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"C-absent", "C-blank"}, isEmpty,
			"absent and present-but-empty must both count as empty")

		notEmpty := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "client",
			Props: []store.PropPredicate{
				{Property: "billing_email", Op: store.PropNotEqual},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"C-set"}, notEmpty)
	})

	// An unset property must NOT satisfy an exclusion filter, or every
	// `prop!=value` query silently widens to include unset rows.
	t.Run("Props_exclusion_does_not_widen", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "task", "T-doing", map[string]any{"status": "doing"})
		seedEntityWithProps(t, s, "task", "T-todo", map[string]any{"status": "todo"})
		seedEntityWithProps(t, s, "task", "T-unset", nil)

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "task",
			Props: []store.PropPredicate{
				{Property: "status", Op: store.PropNotEqual, Value: "doing"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"T-todo"}, got,
			"an entity with no status is not in the 'status != doing' population")
	})

	// PropNotEqualOrEmpty is the Lua `~=` reading and the deliberate
	// counterpart to the case above: the SAME rows, plus the unset and
	// blank ones. It exists because internal/predicate's documented
	// equality table has `nil == anything -> false`, so `nil ~= 'doing'`
	// is TRUE — while PropNotEqual (the filter-DSL reading) excludes it.
	//
	// The pairing is the point: lowering a predicate `~=` to PropNotEqual
	// would drop rows the Go pass keeps, which is a pre-filter removing
	// rows the authoritative pass would return. Pinned on every backend
	// because pgstore renders it in SQL and the naive evaluator decides it
	// in Go.
	t.Run("Props_not_equal_or_empty_includes_unset", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "task", "T-doing", map[string]any{"status": "doing"})
		seedEntityWithProps(t, s, "task", "T-todo", map[string]any{"status": "todo"})
		seedEntityWithProps(t, s, "task", "T-blank", map[string]any{"status": ""})
		seedEntityWithProps(t, s, "task", "T-unset", nil)

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "task",
			Props: []store.PropPredicate{
				{Property: "status", Op: store.PropNotEqualOrEmpty, Value: "doing"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"T-blank", "T-todo", "T-unset"}, got,
			"Lua `status ~= doing` is true for an unset or blank status")

		// The two ops must differ ONLY on the empty rows. Asserting the
		// difference directly keeps a future change to either one from
		// quietly collapsing them into the same operator.
		narrow := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "task",
			Props: []store.PropPredicate{
				{Property: "status", Op: store.PropNotEqual, Value: "doing"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"T-todo"}, narrow,
			"PropNotEqual keeps its filter-DSL meaning: empty is not in the population")
	})

	// A scalar `~=` is the negation of the scalar PropEqual: only a stored
	// string equal to Value is excluded. A list or a number under a string
	// declaration binds to nil in internal/predicate, so `~=` is true on it
	// (TKT-I39Y7N4). The loose reading would drop T-list as a member.
	t.Run("Props_scalar_not_equal_or_empty_keeps_off_type_values", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "task", "T-doing", map[string]any{"status": "doing"})
		seedEntityWithProps(t, s, "task", "T-todo", map[string]any{"status": "todo"})
		seedEntityWithProps(t, s, "task", "T-list", map[string]any{"status": []string{"doing"}})
		seedEntityWithProps(t, s, "task", "T-number", map[string]any{"status": 5})
		seedEntityWithProps(t, s, "task", "T-unset", nil)

		for _, tc := range []struct {
			value string
			want  []string
		}{
			{"doing", []string{"T-list", "T-number", "T-todo", "T-unset"}},
			{"5", []string{"T-doing", "T-list", "T-number", "T-todo", "T-unset"}},
		} {
			got := runGraphQuery(t, s, store.GraphQuery{
				EntityType: "task",
				Props: []store.PropPredicate{
					{Property: "status", Op: store.PropNotEqualOrEmpty, Value: tc.value, Scalar: true},
				},
				Faces: store.InWorld(store.TrivialScope()),
			})
			require.Equal(t, tc.want, got, "scalar status ~= %q", tc.value)
		}
	})

	t.Run("Props_equal_or_empty_includes_unset", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "task", "T-false", map[string]any{"blocked": false})
		seedEntityWithProps(t, s, "task", "T-true", map[string]any{"blocked": true})
		seedEntityWithProps(t, s, "task", "T-text", map[string]any{"blocked": "false"})
		seedEntityWithProps(t, s, "task", "T-list", map[string]any{"blocked": []string{"false"}})
		seedEntityWithProps(t, s, "task", "T-blank", map[string]any{"blocked": ""})
		seedEntityWithProps(t, s, "task", "T-empty-list", map[string]any{"blocked": []string{}})
		seedEntityWithProps(t, s, "task", "T-unset", nil)

		for _, tc := range []struct {
			name   string
			value  string
			scalar bool
			want   []string
		}{
			{"false", "false", false,
				[]string{"T-blank", "T-empty-list", "T-false", "T-list", "T-text", "T-unset"}},
			{"true", "true", false, []string{"T-blank", "T-empty-list", "T-true", "T-unset"}},
			{"scalar", "false", true, []string{"T-blank", "T-empty-list", "T-text", "T-unset"}},
			{"no match", "maybe", false, []string{"T-blank", "T-empty-list", "T-unset"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got := runGraphQuery(t, s, store.GraphQuery{
					EntityType: "task",
					Props: []store.PropPredicate{
						{Property: "blocked", Op: store.PropEqualOrEmpty, Value: tc.value, Scalar: tc.scalar},
					},
					Faces: store.InWorld(store.TrivialScope()),
				})
				require.Equal(t, tc.want, got)
			})
		}

		var err error
		for _, e := range s.GraphQuery(context.Background(), store.GraphQuery{
			EntityType: "task",
			Props:      []store.PropPredicate{{Property: "blocked", Op: store.PropEqualOrEmpty}},
			Faces:      store.InWorld(store.TrivialScope()),
		}) {
			if e != nil {
				err = e
				break
			}
		}
		require.ErrorIs(t, err, store.ErrInvalidQuery, "an empty Value is refused")
	})

	// Narrowing is the caller-supplied disjunction, and the assertion that
	// matters is that it NARROWS: it is ANDed with everything else, never
	// OR-ed into the authorization predicates. A caller branch that became
	// an alternative route to authorization would be a privilege
	// escalation, so the composition is pinned on every backend rather than
	// left to each one's SQL.
	t.Run("Narrowing_is_ANDed_not_ORed", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "task", "T-open-mine",
			map[string]any{"status": "open", "owner": "me"})
		seedEntityWithProps(t, s, "task", "T-open-yours",
			map[string]any{"status": "open", "owner": "you"})
		seedEntityWithProps(t, s, "task", "T-done-mine",
			map[string]any{"status": "done", "owner": "me"})

		// Props is the ceiling stand-in (status=open); Narrowing is the
		// caller's filter (owner=me OR owner=nobody). A row must satisfy
		// BOTH, so T-done-mine is excluded even though it matches a
		// narrowing branch — that exclusion is the escalation guard.
		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "task",
			Props: []store.PropPredicate{
				{Property: "status", Op: store.PropEqual, Value: "open"},
			},
			Narrowing: []store.NarrowBranch{
				{Props: []store.PropPredicate{{Property: "owner", Op: store.PropEqual, Value: "me"}}},
				{Props: []store.PropPredicate{{Property: "owner", Op: store.PropEqual, Value: "nobody"}}},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"T-open-mine"}, got,
			"a narrowing branch must not admit a row the rest of the query excludes")

		// Within a branch the props are ANDed; across branches they are ORed.
		both := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "task",
			Narrowing: []store.NarrowBranch{
				{Props: []store.PropPredicate{
					{Property: "status", Op: store.PropEqual, Value: "done"},
					{Property: "owner", Op: store.PropEqual, Value: "me"},
				}},
				{Props: []store.PropPredicate{{Property: "owner", Op: store.PropEqual, Value: "you"}}},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"T-done-mine", "T-open-yours"}, both,
			"branches are ORed; props within a branch are ANDed")

		// No branches is no constraint, not an empty result.
		none := runGraphQuery(t, s, store.GraphQuery{EntityType: "task", Faces: store.InWorld(store.TrivialScope())})
		require.Len(t, none, 3, "an absent Narrowing constrains nothing")
	})

	// Ordered comparison carries GraphQuery.OrderBy's contract — byte-wise
	// on the string form — so a range predicate and a sort agree about what
	// "larger" means. ISO-8601 dates are the motivating shape: their byte
	// order IS their order.
	//
	// The list and empty cases are the parity-critical ones. Go renders a
	// list as `[a b]` and postgres `->>` renders it as `["a", "b"]`, so any
	// byte-wise answer over a list would be backend-dependent; both sides
	// must refuse the shape rather than pick one rendering. Empty is
	// excluded for the same reason PropNotEqual excludes it, and because
	// SQL NULL comparison is not true either.
	t.Run("Props_ordered_comparison", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "task", "T-early", map[string]any{"due": "2026-09-01"})
		seedEntityWithProps(t, s, "task", "T-bound", map[string]any{"due": "2026-09-11"})
		seedEntityWithProps(t, s, "task", "T-late", map[string]any{"due": "2026-09-20"})
		seedEntityWithProps(t, s, "task", "T-blank", map[string]any{"due": ""})
		seedEntityWithProps(t, s, "task", "T-unset", nil)
		seedEntityWithProps(t, s, "task", "T-list", map[string]any{"due": []string{"2026-09-20", "x"}})

		for _, tc := range []struct {
			name string
			op   store.PropOp
			want []string
		}{
			{"gte is inclusive at the bound", store.PropGreaterEqual, []string{"T-bound", "T-late"}},
			{"lte is inclusive at the bound", store.PropLessEqual, []string{"T-bound", "T-early"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got := runGraphQuery(t, s, store.GraphQuery{
					EntityType: "task",
					Props: []store.PropPredicate{
						{Property: "due", Op: tc.op, Value: "2026-09-11"},
					},
					Faces: store.InWorld(store.TrivialScope()),
				})
				require.Equal(t, tc.want, got,
					"empty, unset and list values are outside every ordered range")
			})
		}
	})

	// Value-shape parity. The naive backend compares Go values via
	// propmatch; pgstore compares jsonb in SQL. Every shape a property
	// can hold must land on the same answer in both, or a query means
	// different things per backend — the failure AGENTS.md's parity rule
	// exists to prevent. Lists are the shape most likely to break: `->>`
	// renders an array as JSON text, so a naive `slices.Contains` match
	// and a SQL `= 'a'` disagree unless the SQL branches on type.
	t.Run("Props_value_shapes", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "doc", "D-str", map[string]any{"p": "a"})
		seedEntityWithProps(t, s, "doc", "D-otherstr", map[string]any{"p": "z"})
		seedEntityWithProps(t, s, "doc", "D-blank", map[string]any{"p": ""})
		seedEntityWithProps(t, s, "doc", "D-absent", nil)
		seedEntityWithProps(t, s, "doc", "D-emptylist", map[string]any{"p": []any{}})
		seedEntityWithProps(t, s, "doc", "D-list", map[string]any{"p": []any{"a", "b"}})
		seedEntityWithProps(t, s, "doc", "D-otherlist", map[string]any{"p": []any{"x"}})
		seedEntityWithProps(t, s, "doc", "D-int", map[string]any{"p": 3})
		seedEntityWithProps(t, s, "doc", "D-bool", map[string]any{"p": true})

		shapeCases := []struct {
			name string
			pred store.PropPredicate
			want []string
		}{
			{
				// An empty list is as empty as an absent key: a
				// multi-select with nothing selected reads as unset.
				name: "is-empty covers absent, blank and empty list",
				pred: store.PropPredicate{Property: "p", Op: store.PropEqual},
				want: []string{"D-absent", "D-blank", "D-emptylist"},
			},
			{
				name: "is-not-empty is the exact complement",
				pred: store.PropPredicate{Property: "p", Op: store.PropNotEqual},
				want: []string{"D-bool", "D-int", "D-list", "D-otherlist", "D-otherstr", "D-str"},
			},
			{
				// Multi-select: a list matches when ANY element does.
				name: "equality matches scalar and list membership",
				pred: store.PropPredicate{Property: "p", Op: store.PropEqual, Value: "a"},
				want: []string{"D-list", "D-str"},
			},
			{
				name: "scalar equality excludes list and non-string shapes",
				pred: store.PropPredicate{Property: "p", Op: store.PropEqual, Value: "a", Scalar: true},
				want: []string{"D-str"},
			},
			{
				// Exclusion must not sweep in the empty rows.
				name: "exclusion excludes matches and empties",
				pred: store.PropPredicate{Property: "p", Op: store.PropNotEqual, Value: "a"},
				want: []string{"D-bool", "D-int", "D-otherlist", "D-otherstr"},
			},
			{
				name: "int compares by text form",
				pred: store.PropPredicate{Property: "p", Op: store.PropEqual, Value: "3"},
				want: []string{"D-int"},
			},
			{
				name: "bool compares by text form",
				pred: store.PropPredicate{Property: "p", Op: store.PropEqual, Value: "true"},
				want: []string{"D-bool"},
			},
		}
		for _, tc := range shapeCases {
			t.Run(tc.name, func(t *testing.T) {
				got := runGraphQuery(t, s, store.GraphQuery{
					EntityType: "doc",
					Props:      []store.PropPredicate{tc.pred},
					Faces:      store.InWorld(store.TrivialScope()),
				})
				require.Equal(t, tc.want, got)
			})
		}
	})

	t.Run("Props_combine_with_relation_predicate", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "ticket", "TKT-1", map[string]any{"status": "ready"})
		seedEntityWithProps(t, s, "ticket", "TKT-2", map[string]any{"status": "done"})
		seedGraphQueryEntities(t, s, "person", "alice")
		mustRel(t, s, "alice", "owns", "TKT-1")
		mustRel(t, s, "alice", "owns", "TKT-2")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			Props: []store.PropPredicate{
				{Property: "status", Op: store.PropEqual, Value: "ready"},
			},
			HasInbound: &store.RelationPredicate{
				Endpoints: []string{"alice"},
				OfTypes:   []string{"owns"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"TKT-1"}, got)
	})

	// Negation: "entities with no outbound edge of this type at all".
	// Endpoints empty means "any endpoint", so this is a pure absence
	// query — the analyze_orphans / missing-billing-contact shape.
	t.Run("Negate_outbound_absence", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1", "TKT-2", "TKT-3")
		seedGraphQueryEntities(t, s, "feature", "FEAT-1")
		mustRel(t, s, "TKT-1", "implements", "FEAT-1")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasOutbound: &store.RelationPredicate{
				OfTypes: []string{"implements"},
				Negate:  true,
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"TKT-2", "TKT-3"}, got)
	})

	t.Run("Negate_inbound_absence", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1", "TKT-2")
		seedGraphQueryEntities(t, s, "person", "alice")
		mustRel(t, s, "alice", "owns", "TKT-1")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{
				OfTypes: []string{"owns"},
				Negate:  true,
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"TKT-2"}, got)
	})

	// Negation with named endpoints is narrower than absence: TKT-2 has
	// an owner, just not alice, so it matches "not owned by alice".
	t.Run("Negate_with_named_endpoints", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1", "TKT-2")
		seedGraphQueryEntities(t, s, "person", "alice", "bob")
		mustRel(t, s, "alice", "owns", "TKT-1")
		mustRel(t, s, "bob", "owns", "TKT-2")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{
				Endpoints: []string{"alice"},
				OfTypes:   []string{"owns"},
				Negate:    true,
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"TKT-2"}, got)
	})

	// A non-negated predicate with no endpoints is an EXISTENCE query —
	// the mirror of the absence case above. Pinned so the "empty
	// Endpoints means any" rule holds in both polarities.
	t.Run("AnyEndpoint_existence", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1", "TKT-2")
		seedGraphQueryEntities(t, s, "feature", "FEAT-1")
		mustRel(t, s, "TKT-1", "implements", "FEAT-1")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasOutbound: &store.RelationPredicate{
				OfTypes: []string{"implements"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"TKT-1"}, got)
	})

	t.Run("Props_and_Negate_in_GraphCount", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "task", "T-1", map[string]any{"status": "doing"})
		seedEntityWithProps(t, s, "task", "T-2", map[string]any{"status": "todo"})
		seedEntityWithProps(t, s, "task", "T-3", map[string]any{"status": "doing"})

		matched, total, err := s.GraphCount(context.Background(), store.GraphQuery{
			EntityType: "task",
			Props: []store.PropPredicate{
				{Property: "status", Op: store.PropEqual, Value: "doing"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.NoError(t, err)
		require.Equal(t, 2, matched)
		require.Equal(t, 3, total, "total ignores predicates")
	})

	t.Run("Props_in_MatchingIDs", func(t *testing.T) {
		s := f(t)
		seedEntityWithProps(t, s, "task", "T-1", map[string]any{"status": "doing"})
		seedEntityWithProps(t, s, "task", "T-2", map[string]any{"status": "todo"})

		got, err := store.MatchingIDs(context.Background(), s, store.GraphQuery{
			EntityType: "task",
			Props: []store.PropPredicate{
				{Property: "status", Op: store.PropEqual, Value: "doing"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		}, []string{"T-1", "T-2"})
		require.NoError(t, err)
		require.Equal(t, map[string]bool{"T-1": true, "T-2": false}, got)
	})

	t.Run("HasOutbound_direct", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1", "TKT-2")
		seedGraphQueryEntities(t, s, "feature", "FEAT-1")
		mustRel(t, s, "TKT-1", "implements", "FEAT-1")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasOutbound: &store.RelationPredicate{
				Endpoints: []string{"FEAT-1"},
				OfTypes:   []string{"implements"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"TKT-1"}, got)
	})

	t.Run("InheritThrough_endpoint_expansion", func(t *testing.T) {
		// alice in group engineering; engineering has owns→TKT-1.
		// Without InheritThrough alice has no direct edge to TKT-1.
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1")
		seedGraphQueryEntities(t, s, "person", "alice")
		seedGraphQueryEntities(t, s, "team", "engineering")
		mustRel(t, s, "alice", "member-of", "engineering")
		mustRel(t, s, "engineering", "owns", "TKT-1")

		// Without expansion: alice owns nothing.
		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{
				Endpoints: []string{"alice"},
				OfTypes:   []string{"owns"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Empty(t, got, "without InheritThrough, no expansion")

		// With expansion: engineering is reachable from alice.
		got = runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{
				Endpoints:      []string{"alice"},
				OfTypes:        []string{"owns"},
				InheritThrough: []string{"member-of"},
				Depth:          3,
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"TKT-1"}, got)
	})

	t.Run("EntityInheritThrough_entity_expansion", func(t *testing.T) {
		// D-secret belongs-to F-eng. alice owns F-eng. With
		// EntityInheritThrough, D-secret's ancestor F-eng surfaces
		// the inbound owns.
		s := f(t)
		seedGraphQueryEntities(t, s, "document", "D-secret")
		seedGraphQueryEntities(t, s, "folder", "F-eng")
		seedGraphQueryEntities(t, s, "person", "alice")
		mustRel(t, s, "D-secret", "belongs-to", "F-eng")
		mustRel(t, s, "alice", "owns", "F-eng")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "document",
			HasInbound: &store.RelationPredicate{
				Endpoints:            []string{"alice"},
				OfTypes:              []string{"owns"},
				EntityInheritThrough: []string{"belongs-to"},
				EntityDepth:          3,
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"D-secret"}, got)
	})

	t.Run("Both_expansions_compose", func(t *testing.T) {
		// alice → engineering (group) → owns F-eng → contains D-secret.
		s := f(t)
		seedGraphQueryEntities(t, s, "document", "D-secret")
		seedGraphQueryEntities(t, s, "folder", "F-eng")
		seedGraphQueryEntities(t, s, "person", "alice")
		seedGraphQueryEntities(t, s, "team", "engineering")
		mustRel(t, s, "alice", "member-of", "engineering")
		mustRel(t, s, "engineering", "owns", "F-eng")
		mustRel(t, s, "D-secret", "belongs-to", "F-eng")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "document",
			HasInbound: &store.RelationPredicate{
				Endpoints:            []string{"alice"},
				OfTypes:              []string{"owns"},
				InheritThrough:       []string{"member-of"},
				Depth:                3,
				EntityInheritThrough: []string{"belongs-to"},
				EntityDepth:          3,
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"D-secret"}, got)
	})

	t.Run("OfTypes_filter", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1", "TKT-2")
		seedGraphQueryEntities(t, s, "person", "alice")
		mustRel(t, s, "alice", "owns", "TKT-1")
		mustRel(t, s, "alice", "watches", "TKT-2")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{
				Endpoints: []string{"alice"},
				OfTypes:   []string{"owns"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"TKT-1"}, got, "watches must not match")
	})

	t.Run("SelfLoop_terminates", func(t *testing.T) {
		// alice → member-of → alice. Walk must terminate.
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1")
		seedGraphQueryEntities(t, s, "person", "alice")
		mustRel(t, s, "alice", "member-of", "alice")
		mustRel(t, s, "alice", "owns", "TKT-1")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{
				Endpoints:      []string{"alice"},
				OfTypes:        []string{"owns"},
				InheritThrough: []string{"member-of"},
				Depth:          5,
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"TKT-1"}, got)
	})

	t.Run("Cycle_terminates", func(t *testing.T) {
		// A → B → C → A via member-of. Walk from A must hit {A,B,C}
		// and stop; the C→A back-edge must not cause infinite loop.
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1")
		seedGraphQueryEntities(t, s, "team", "A", "B", "C")
		mustRel(t, s, "A", "member-of", "B")
		mustRel(t, s, "B", "member-of", "C")
		mustRel(t, s, "C", "member-of", "A")
		mustRel(t, s, "C", "owns", "TKT-1")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{
				Endpoints:      []string{"A"},
				OfTypes:        []string{"owns"},
				InheritThrough: []string{"member-of"},
				Depth:          5,
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Equal(t, []string{"TKT-1"}, got)
	})

	t.Run("Depth_zero_is_no_op", func(t *testing.T) {
		// Depth=0 disables expansion even if InheritThrough is set —
		// only the direct seed matches.
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1")
		seedGraphQueryEntities(t, s, "person", "alice")
		seedGraphQueryEntities(t, s, "team", "engineering")
		mustRel(t, s, "alice", "member-of", "engineering")
		mustRel(t, s, "engineering", "owns", "TKT-1")

		got := runGraphQuery(t, s, store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{
				Endpoints:      []string{"alice"},
				OfTypes:        []string{"owns"},
				InheritThrough: []string{"member-of"},
				Depth:          0,
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.Empty(t, got, "Depth=0 must not expand")
	})

	t.Run("Depth_above_cap_is_refused", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1")
		over := store.MaxRelationDepth + 1
		cases := map[string]store.GraphQuery{
			"Depth": {EntityType: "ticket", HasInbound: &store.RelationPredicate{
				Endpoints: []string{"alice"}, OfTypes: []string{"owns"},
				InheritThrough: []string{"member-of"}, Depth: over,
			}},
			"EntityDepth": {EntityType: "ticket", HasOutbound: &store.RelationPredicate{
				OfTypes: []string{"owns"}, EntityInheritThrough: []string{"partOf"}, EntityDepth: over,
			}},
			"Related": {EntityType: "ticket", Related: []store.DirectedRelation{{Incoming: true, Pred: store.RelationPredicate{
				Endpoints: []string{"alice"}, InheritThrough: []string{"member-of"}, Depth: over,
			}}}},
		}
		for name, q := range cases {
			q.Faces = store.InWorld(store.TrivialScope())
			require.ErrorIs(t, graphQueryErr(t, s, q), store.ErrInvalidQuery, name)
			_, _, err := s.GraphCount(ctx(), q)
			require.ErrorIs(t, err, store.ErrInvalidQuery, name+" GraphCount")
		}
		q := cases["Depth"]
		q.HasInbound.Depth = store.MaxRelationDepth
		q.Faces = store.InWorld(store.TrivialScope())
		require.NoError(t, graphQueryErr(t, s, q), "the cap itself is allowed")
	})

	t.Run("GraphCount_matched_and_total", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1", "TKT-2", "TKT-3")
		seedGraphQueryEntities(t, s, "person", "alice")
		mustRel(t, s, "alice", "owns", "TKT-1")
		mustRel(t, s, "alice", "owns", "TKT-2")

		matched, total, err := s.GraphCount(ctx(), store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{
				Endpoints: []string{"alice"},
				OfTypes:   []string{"owns"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		})
		require.NoError(t, err)
		require.Equal(t, 2, matched, "2 of 3 tickets are alice-owned")
		require.Equal(t, 3, total, "3 tickets exist regardless of predicate")
	})

	t.Run("MatchingIDs_filters_to_candidate_set", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1", "TKT-2", "TKT-3")
		seedGraphQueryEntities(t, s, "person", "alice")
		mustRel(t, s, "alice", "owns", "TKT-1")
		mustRel(t, s, "alice", "owns", "TKT-2")

		got, err := store.MatchingIDs(ctx(), s, store.GraphQuery{
			EntityType: "ticket",
			HasInbound: &store.RelationPredicate{
				Endpoints: []string{"alice"},
				OfTypes:   []string{"owns"},
			},
			Faces: store.InWorld(store.TrivialScope()),
		}, []string{"TKT-1", "TKT-2", "TKT-3"})
		require.NoError(t, err)
		require.Equal(t, map[string]bool{"TKT-1": true, "TKT-2": true, "TKT-3": false}, got)
	})

	t.Run("MatchingIDs_returns_all_input_ids", func(t *testing.T) {
		// Contract: every input id is present in the result map.
		// Callers distinguish "absent because no-match" (false in map)
		// from "not in store at all" (also false). An implementation
		// that silently drops ids would break the single-entity
		// visibility check.
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1")

		got, err := store.MatchingIDs(ctx(), s, store.GraphQuery{
			EntityType: "ticket",
			Faces:      store.InWorld(store.TrivialScope()),
		}, []string{"TKT-1", "nonexistent"})
		require.NoError(t, err)
		require.Equal(t, map[string]bool{"TKT-1": true, "nonexistent": false}, got)
	})

	t.Run("MatchingIDs_empty_input_returns_empty_map", func(t *testing.T) {
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1", "TKT-2")

		got, err := store.MatchingIDs(ctx(), s, store.GraphQuery{
			EntityType: "ticket",
			Faces:      store.InWorld(store.TrivialScope()),
		}, nil)
		require.NoError(t, err)
		require.Empty(t, got)
	})

	t.Run("MatchingIDs_wrong_type_does_not_match", func(t *testing.T) {
		// A candidate id that exists in the store but as a different
		// type must map to false — the predicate is type-scoped.
		s := f(t)
		seedGraphQueryEntities(t, s, "ticket", "TKT-1")
		seedGraphQueryEntities(t, s, "feature", "FEAT-1")

		got, err := store.MatchingIDs(ctx(), s, store.GraphQuery{
			EntityType: "ticket",
			Faces:      store.InWorld(store.TrivialScope()),
		}, []string{"TKT-1", "FEAT-1"})
		require.NoError(t, err)
		require.Equal(t, map[string]bool{"TKT-1": true, "FEAT-1": false}, got)
	})
}

// seedGraphQueryEntities creates entities of the given type with the
// given IDs.
func seedGraphQueryEntities(t *testing.T, s store.Store, typ string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		e := entity.New(id, typ)
		require.NoError(t, s.CreateEntity(ctx(), e), "create %s/%s", typ, id)
	}
}

// seedEntityWithProps creates one entity carrying the given properties.
// A nil value seeds an ABSENT key; an empty string seeds a
// present-but-empty one — the two states the emptiness contract says
// must behave identically.
func seedEntityWithProps(t *testing.T, s store.Store, typ, id string, props map[string]any) {
	t.Helper()
	e := entity.New(id, typ)
	for k, v := range props {
		if v == nil {
			continue // absent key
		}
		e.Properties[k] = v
	}
	require.NoError(t, s.CreateEntity(ctx(), e), "create %s/%s", typ, id)
}

// RunGraphPagingTests pins GraphQuery.OrderBy/Limit/Offset (TKT-1U8XYN):
// byte-wise ordering on the property's string form, a row without the
// property sorting as the largest value, id as tiebreak; a Limit/Offset window
// equal to slicing the full ordered result; GraphCount unaffected by paging;
// headers paging identically.
func RunGraphPagingTests(t *testing.T, f Factory) {
	seed := func(t *testing.T, s store.Store) {
		t.Helper()
		// due values chosen so byte order != insertion order, with two
		// rows sharing a value (tiebreak), two rows without the key, and one
		// row holding a JSON null — which must sort with the absent rows, as
		// SQL's `->>` yields NULL for it.
		dues := []string{"2026-03-01", "", "2026-01-15", "2026-03-01", "", "2025-12-31", "null"}
		for i, due := range dues {
			e := entity.New(fmt.Sprintf("T-%d", i), "ticket")
			e.SetString("title", fmt.Sprintf("Ticket %d", i))
			e.SetString("status", []string{"open", "done"}[i%2])
			switch due {
			case "":
			case "null":
				e.Properties["due"] = nil
			default:
				e.SetString("due", due)
			}
			require.NoError(t, s.CreateEntity(ctx(), e))
		}
	}
	ids := func(t *testing.T, s store.Store, q store.GraphQuery) []string {
		t.Helper()
		var out []string
		for e, err := range s.GraphQuery(ctx(), q) {
			require.NoError(t, err)
			out = append(out, e.ID)
		}
		return out
	}

	t.Run("OrderMissingLastTiebreakID", func(t *testing.T) {
		s := f(t)
		seed(t, s)
		asc := ids(t, s, store.GraphQuery{EntityType: "ticket", OrderBy: []store.OrderSpec{{Property: "due"}}, Faces: store.InWorld(store.TrivialScope())})
		require.Equal(t, []string{"T-5", "T-2", "T-0", "T-3", "T-1", "T-4", "T-6"}, asc)
		// Descending: the absent value is the largest, so the rows without
		// `due` lead (SQL's default null placement; one index, both ways).
		desc := ids(t, s, store.GraphQuery{EntityType: "ticket", OrderBy: []store.OrderSpec{{Property: "due", Descending: true}}, Faces: store.InWorld(store.TrivialScope())})
		require.Equal(t, []string{"T-1", "T-4", "T-6", "T-0", "T-3", "T-2", "T-5"}, desc)
	})

	t.Run("WindowEqualsSlice", func(t *testing.T) {
		s := f(t)
		seed(t, s)
		order := []store.OrderSpec{{Property: "due"}}
		full := ids(t, s, store.GraphQuery{EntityType: "ticket", OrderBy: order, Faces: store.InWorld(store.TrivialScope())})
		for _, w := range []struct{ off, lim int }{{0, 2}, {2, 2}, {4, 10}, {6, 2}, {1, 0}} {
			got := ids(t, s, store.GraphQuery{EntityType: "ticket", OrderBy: order, Offset: w.off, Limit: w.lim, Faces: store.InWorld(store.TrivialScope())})
			end := len(full)
			if w.lim > 0 && w.off+w.lim < end {
				end = w.off + w.lim
			}
			var want []string
			if w.off < len(full) {
				want = full[w.off:end]
			}
			require.Equal(t, want, got, "offset %d limit %d", w.off, w.lim)
		}
	})

	t.Run("CountIgnoresPaging", func(t *testing.T) {
		s := f(t)
		seed(t, s)
		q := store.GraphQuery{
			EntityType: "ticket",
			Props:      []store.PropPredicate{{Property: "status", Op: store.PropEqual, Value: "open"}},
			OrderBy:    []store.OrderSpec{{Property: "due"}}, Limit: 1, Offset: 1,
			Faces: store.InWorld(store.TrivialScope()),
		}
		matched, _, err := s.GraphCount(ctx(), q)
		require.NoError(t, err)
		require.Equal(t, 4, matched)
		require.Len(t, ids(t, s, q), 1)
	})

	t.Run("CountMatchedEqualsGraphCountMatched", func(t *testing.T) {
		s := f(t)
		seed(t, s)
		q := store.GraphQuery{
			EntityType: "ticket",
			Props:      []store.PropPredicate{{Property: "status", Op: store.PropEqual, Value: "done"}},
			OrderBy:    []store.OrderSpec{{Property: "due"}}, Limit: 1,
			Faces: store.InWorld(store.TrivialScope()),
		}
		matched, _, err := s.GraphCount(ctx(), q)
		require.NoError(t, err)
		got, err := store.CountMatched(ctx(), s, q)
		require.NoError(t, err)
		require.Equal(t, matched, got)
		require.Equal(t, 3, got, "T-1, T-3, T-5 are done")
	})

	t.Run("HeadersPageTheSame", func(t *testing.T) {
		s := f(t)
		seed(t, s)
		q := store.GraphQuery{EntityType: "ticket", OrderBy: []store.OrderSpec{{Property: "due", Descending: true}}, Limit: 3, Faces: store.InWorld(store.TrivialScope())}
		want := ids(t, s, q)
		var got []string
		for h, err := range store.GraphQueryHeaders(ctx(), s, q) {
			require.NoError(t, err)
			got = append(got, h.ID)
		}
		require.Equal(t, want, got)
	})
}

// RunGraphHeaderTests pins the content-free projection of GraphQuery
// (TKT-1U8XYN): for a type-plus-property query and a relation-predicate
// query, store.GraphQueryHeaders yields exactly HeaderOf(row) for every row
// GraphQuery yields, in the same order — whether the backend implements
// store.GraphHeaderQueryer natively or through the generic fallback.
func RunGraphHeaderTests(t *testing.T, f Factory) {
	t.Run("HeadersMatchRows", func(t *testing.T) {
		s := f(t)
		for i := range 6 {
			e := entity.New(fmt.Sprintf("T-%d", i), "ticket")
			e.SetString("title", fmt.Sprintf("Ticket %d", i))
			e.SetString("status", []string{"open", "done"}[i%2])
			e.Content = strings.Repeat("body ", 50)
			require.NoError(t, s.CreateEntity(ctx(), e))
		}
		require.NoError(t, s.CreateEntity(ctx(), entity.New("F-1", "feature")))
		mustRel(t, s, "T-1", "implements", "F-1")
		mustRel(t, s, "T-3", "implements", "F-1")

		queries := []store.GraphQuery{
			{EntityType: "ticket", Faces: store.InWorld(store.TrivialScope())},
			{EntityType: "ticket", Props: []store.PropPredicate{{Property: "status", Op: store.PropEqual, Value: "open"}}, Faces: store.InWorld(store.TrivialScope())},
			{EntityType: "ticket", HasOutbound: &store.RelationPredicate{OfTypes: []string{"implements"}}, Faces: store.InWorld(store.TrivialScope())},
		}
		for i, q := range queries {
			var want []store.EntityHeader
			for e, err := range s.GraphQuery(ctx(), q) {
				require.NoError(t, err)
				want = append(want, store.HeaderOf(e))
			}
			var got []store.EntityHeader
			for h, err := range store.GraphQueryHeaders(ctx(), s, q) {
				require.NoError(t, err)
				got = append(got, h)
			}
			require.NotEmpty(t, want, "query %d matched nothing; fixture is wrong", i)
			require.Len(t, got, len(want), "query %d", i)
			for j := range want {
				require.Equal(t, want[j].ID, got[j].ID, "query %d row %d", i, j)
				require.Equal(t, want[j].Type, got[j].Type)
				require.Equal(t, want[j].Face, got[j].Face)
				require.Equal(t, want[j].Properties, got[j].Properties)
			}
		}
	})
}

// mustRel creates a relation; fails the test on error.
func mustRel(t *testing.T, s store.Store, from, relType, to string) {
	t.Helper()
	_, err := s.CreateRelation(ctx(), entity.RelationKey{From: from, Type: relType, To: to}, nil)
	require.NoError(t, err, "%s --%s--> %s", from, relType, to)
}

// runGraphQuery runs q and returns matched entity IDs in sorted order.
func runGraphQuery(t *testing.T, s store.Store, q store.GraphQuery) []string {
	t.Helper()
	var ids []string
	for e, err := range s.GraphQuery(context.Background(), q) {
		require.NoError(t, err)
		ids = append(ids, e.ID)
	}
	slices.Sort(ids)
	return ids
}

// testBranchProps pins GraphBranch.Props, the shape of a role that reads only
// the rows with a property value (TKT-FUW942A). An absent, null, empty or
// list value never equals a Scalar literal.
func testBranchProps(t *testing.T, f Factory) {
	t.Helper()
	s := f(t)
	for id, props := range map[string]map[string]any{
		"TKT-1": {"privacy": "everyone"},
		"TKT-2": {"privacy": "team"},
		"TKT-3": {"privacy": "team"},
		"TKT-4": {"privacy": "private"},
		"TKT-5": {},
		"TKT-6": {"privacy": ""},
		"TKT-7": {"privacy": nil},
		"TKT-8": {"privacy": []any{"everyone", "private"}},
	} {
		seedEntityWithProps(t, s, "ticket", id, props)
	}
	seedGraphQueryEntities(t, s, "person", "alice")
	for _, id := range []string{"TKT-2", "TKT-4"} {
		mustRel(t, s, "alice", "covers", id)
	}
	is := func(v string) []store.PropPredicate {
		return []store.PropPredicate{{Property: "privacy", Op: store.PropEqual, Value: v, Scalar: true}}
	}
	covers := &store.RelationPredicate{Endpoints: []string{"alice"}, OfTypes: []string{"covers"}}
	q := store.GraphQuery{
		EntityType: "ticket",
		Faces:      store.InWorld(store.TrivialScope()),
		Any: []store.GraphBranch{
			{Props: is("everyone")},
			{HasInbound: covers, Props: is("team")},
		},
	}
	require.Equal(t, []string{"TKT-1", "TKT-2"}, runGraphQuery(t, s, q))
	matched, _, err := s.GraphCount(context.Background(), q)
	require.NoError(t, err)
	require.Equal(t, 2, matched)

	q.Any = []store.GraphBranch{{Props: append(is("team"),
		store.PropPredicate{Property: "privacy", Op: store.PropEqual, Value: "everyone", Scalar: true})}}
	require.Empty(t, runGraphQuery(t, s, q), "the Props of one branch are ANDed")

	q.Any = []store.GraphBranch{{Props: []store.PropPredicate{{Property: "privacy", Op: store.PropOp(9999), Value: "x"}}}}
	_, _, err = s.GraphCount(context.Background(), q)
	require.ErrorIs(t, err, store.ErrInvalidQuery)
}
