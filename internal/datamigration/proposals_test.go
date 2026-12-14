package datamigration

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// recordedRefs records what a migration tells the proposals. It also looks at the
// rows at that moment, because the proposals must come after the committed change.
type recordedRefs struct {
	t     *testing.T
	st    store.Store
	fail  error
	calls []string
}

func (r *recordedRefs) FaceMoved(ctx context.Context, typ, id string, from, to entity.Face) error {
	_, err := r.st.GetEntity(ctx, entity.Ref{ID: id, Face: to})
	require.NoError(r.t, err, "the row must be at its new content state already")
	r.calls = append(r.calls, fmt.Sprintf("%s %s %s>%s", typ, id, from, to))
	return r.fail
}

func (r *recordedRefs) EntityDeleted(ctx context.Context, id string) error {
	n, err := r.st.CountEntities(ctx, store.EntityQuery{IDs: []string{id}, Faces: store.AllFaces()})
	require.NoError(r.t, err)
	assert.Zero(r.t, n, "the row must be gone already")
	r.calls = append(r.calls, "deleted "+id)
	return r.fail
}

func (r *recordedRefs) sorted() []string { return slices.Sorted(slices.Values(r.calls)) }

func withoutPersons() *metamodel.Metamodel {
	m := metaV1()
	delete(m.Entities, "person")
	return m
}

// TestMigration_ProposalsFollow runs each step that moves or deletes rows, with a
// proposal store that works and with one that fails. A failure never stops the
// migration, because the sweep finds what is left.
func TestMigration_ProposalsFollow(t *testing.T) {
	cases := map[string]struct {
		from, to *metamodel.Metamodel
		steps    string
		want     []string
	}{
		"rename_face": {
			from: facedMeta("en", "nl"), to: facedMeta("en", "nl-be"),
			steps: "  - rename_face: {entity: task, from: nl, to: nl-be}\n",
			want:  []string{"task TSK-1 nl>nl-be"},
		},
		"migrate_face": {
			from: metaV1(), to: facedV1(), steps: migrateTaskFaces,
			want: []string{"task TSK-1 >draft", "task TSK-2 >draft", "task TSK-3 >published"},
		},
		"drop_entities": {
			from: metaV1(), to: withoutPersons(), steps: "  - drop_entities: {type: person}\n",
			want: []string{"deleted PER-1"},
		},
	}
	for name, tc := range cases {
		for mode, fail := range map[string]error{"working store": nil, "failing store": errors.New("down")} {
			t.Run(name+" with a "+mode, func(t *testing.T) {
				st := seedStore(t)
				if name == "rename_face" {
					require.NoError(t, st.CreateEntity(t.Context(), &entity.Entity{
						ID: "TSK-1", Type: "task", Face: "nl", Properties: map[string]any{"title": "een"},
					}))
				}
				refs := &recordedRefs{t: t, st: st, fail: fail}
				f := mustParse(t, testName("step"), mustFileYAML(t, tc.from, tc.to, tc.steps))
				r := newTestRunner(t, Deps{
					Store: st, Meta: tc.to, State: newFakeKV(), Audit: audit.NewMemory(), Proposals: refs,
				})
				_, err := r.Run(t.Context(), []*File{f}, false)
				require.NoError(t, err)
				assert.Empty(t, refs.calls, "a dry run tells nothing")
				_, err = r.Run(t.Context(), []*File{f}, true)
				require.NoError(t, err)
				assert.Equal(t, tc.want, refs.sorted())
			})
		}
	}
}

// A row that stays, because its move failed, keeps its proposals.
func TestMigrateFace_FailedMoveLeavesTheProposals(t *testing.T) {
	st := &txFailsOnce{Store: seedStore(t)}
	refs := &recordedRefs{t: t, st: st}
	f := mustParse(t, testName("faces"), mustFileYAML(t, metaV1(), facedV1(), migrateTaskFaces))
	r := newTestRunner(t, Deps{Store: st, State: newFakeKV(), Audit: audit.NewMemory(), Proposals: refs})
	_, err := r.Run(t.Context(), []*File{f}, true)
	require.ErrorIs(t, err, errTxDown)
	assert.Empty(t, refs.calls)
}

func TestAdopt_ProposalsFollow(t *testing.T) {
	st := seedStore(t)
	deps := adoptDeps(t, st, "draft", "published")
	refs := &recordedRefs{t: t, st: st}
	deps.Proposals = refs
	_, err := Adopt(t.Context(), deps, AdoptRequest{
		Entity: "task", Property: "status", Apply: true,
		Mapping: map[string]string{"open": "draft", "wip": "draft", "done": "published"},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"task TSK-1 >draft", "task TSK-2 >draft", "task TSK-3 >published"}, refs.sorted())
}

func TestGC_ProposalsFollow(t *testing.T) {
	st, kv, gate, m2 := driftSetup(t)
	refs := &recordedRefs{t: t, st: st}
	g := newTestGC(t, GCDeps{
		Store: st, State: kv, Meta: func() *metamodel.Metamodel { return m2 }, Verdicts: gate, Proposals: refs,
	})
	_, err := g.Tick(t.Context(), true)
	require.NoError(t, err)
	assert.Empty(t, refs.calls)
	g.now = func() time.Time { return time.Now().Add(DefaultGrace + time.Hour) }
	_, err = g.Tick(t.Context(), true)
	require.NoError(t, err)
	assert.Contains(t, refs.calls, "deleted PER-1")
}
