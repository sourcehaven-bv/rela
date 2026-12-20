package appbuild_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/proposalstest"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/script"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

const keeperSchema = `
entities:
  note:
    label: Note
    id_type: manual
    properties: {title: {type: string}}
  step:
    label: Step
    id_type: manual
    properties: {title: {type: string}}
  page:
    label: Page
    id_type: manual
    faces: {draft: {label: Draft}, live: {label: Live}, old: {label: Old}}
    properties: {title: {type: string, required: true}}
  article:
    label: Article
    id_type: manual
    faces: {concept: {label: Concept}, final: {label: Final}, old: {label: Old}}
    properties: {title: {type: string, required: true}}
  sheet:
    label: Sheet
    id_type: manual
    faces: {draft: {label: Draft}, live: {label: Live}, old: {label: Old}}
    properties: {title: {type: string, required: true}}
relations:
  has_step: {from: [note], to: [step], owning: true}
  depends-on: {from: [note, page], to: [note]}
conversions:
  page-to-article:
    from: page
    to: article
    fields: {title: "{{source.title}}"}
    relations: {depends-on: drop}
    faces: {draft: [concept], live: [final], old: [old]}
  page-to-sheet:
    from: page
    to: sheet
    fields: {title: "{{source.title}}"}
    relations: {depends-on: drop}
    faces: {draft: [live], live: [old], old: [draft]}
`

// secretTitle is the stored value that every proposal of these tests copied.
const secretTitle = "secret-title"

// keeperProject is a project through the production wiring, with proposals and a
// clock that the test moves.
type keeperProject struct {
	svc   *appbuild.Services
	props proposals.Store
	log   *audit.Memory
	// elapsed is the time since [proposalstest.T0]; the workers read it too.
	elapsed atomic.Int64
	ids     []string
}

func (p *keeperProject) now() time.Time {
	return proposalstest.T0.Add(time.Duration(p.elapsed.Load()))
}

func newKeeperProject(t *testing.T) *keeperProject {
	t.Helper()
	p := &keeperProject{log: audit.NewMemory()}
	root := t.TempDir()
	writeMetamodelBody(t, root, keeperSchema)
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover(root, fs)
	require.NoError(t, err)
	dsn := backendtest.DSN(t)
	p.props = proposalStoreFor(t, dsn)
	p.svc, err = appbuild.New(appbuild.Config{
		FS: fs, Paths: paths, ScriptEngine: script.NewEngine(), Audit: p.log, DatabaseURL: dsn,
	}, appbuild.WithProposals(p.props), appbuild.WithBackgroundAutomationJobs(), appbuild.WithClock(p.now))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.svc.Close() })
	return p
}

func (p *keeperProject) ctx(t *testing.T) context.Context {
	t.Helper()
	return flowUser(t, p.svc, "alice")
}

// seed stores a row below the hooks.
func (p *keeperProject) seed(t *testing.T, typ, address string) {
	t.Helper()
	ref := mustRef(t, address)
	e := entity.New(ref.ID, typ)
	e.Face = ref.Face
	e.SetString("title", secretTitle)
	require.NoError(t, p.svc.Store().CreateEntity(context.Background(), e))
}

// respell changes only the case of a note's id, below the hooks. The file store
// cannot rename so on a disk that ignores case, so there the row is made again.
func (p *keeperProject) respell(t *testing.T, from, to string) {
	t.Helper()
	st := p.svc.Store()
	if _, ok := st.(store.RetiredIDs); ok {
		_, err := st.RenameFamily(t.Context(), from, to)
		require.NoError(t, err)
		return
	}
	_, err := st.DeleteFamily(t.Context(), from, true)
	require.NoError(t, err)
	p.seed(t, "note", to)
}

func mustRef(t *testing.T, address string) entity.Ref {
	t.Helper()
	ref, err := entity.ParseRef(address)
	require.NoError(t, err)
	return ref
}

// patchOf is a patch of the row at address, with a copy of the stored title.
func patchOf(t *testing.T, address string) proposals.Op {
	t.Helper()
	op := proposalstest.PatchOp("X-1")
	op.Target = mustRef(t, address)
	op.Values[0].Base = json.RawMessage(`"` + secretTitle + `"`)
	return op
}

// propose stores one open changeset with ops.
func (p *keeperProject) propose(t *testing.T, ops ...proposals.Op) proposals.Changeset {
	t.Helper()
	who := proposals.Proposer{Identity: "bot", UserKey: "bot"}
	cs, err := p.props.Create(t.Context(), proposalstest.NewChangeset(who, len(p.ids)+1), p.now())
	require.NoError(t, err)
	cs, err = p.props.Append(t.Context(), cs.ID, who, cs.Source, cs.Revision, ops, p.now())
	require.NoError(t, err)
	p.ids = append(p.ids, cs.ID)
	return cs
}

// held returns the rows that the proposals name, without what they create.
func (p *keeperProject) held(t *testing.T) []string {
	t.Helper()
	refs, err := p.props.StoredRefs(t.Context(), entity.Ref{}, 0)
	require.NoError(t, err)
	out := []string{}
	for _, r := range refs {
		out = append(out, r.String())
	}
	return out
}

// requireNoCopies checks that nothing in the proposals still has the stored title.
func (p *keeperProject) requireNoCopies(t *testing.T) {
	t.Helper()
	for _, id := range p.ids {
		cs, err := p.props.Get(t.Context(), id, p.now())
		require.NoError(t, err)
		raw, err := json.Marshal(cs)
		require.NoError(t, err)
		require.NotContains(t, string(raw), secretTitle)
	}
}

// audited returns the records so far, from the database on a backend that keeps
// them there. That log is written in the background, in order, so a marker at its
// end says that the rest has arrived.
func (p *keeperProject) audited(t *testing.T) []audit.Record {
	t.Helper()
	log := p.svc.AuditLog()
	if log == nil {
		return p.log.Records()
	}
	marker := rand.Text()
	p.svc.Audit().Record(audit.Record{Time: time.Now(), Op: "marker", Summary: marker})
	var recs []audit.Record
	require.Eventually(t, func() bool {
		entries, err := log.Records(context.Background(), 0, 10_000)
		if err != nil || len(entries) == 0 || entries[len(entries)-1].Record.Summary != marker {
			return false
		}
		recs = recs[:0]
		for _, e := range entries {
			recs = append(recs, e.Record)
		}
		return true
	}, 10*time.Second, 5*time.Millisecond)
	return recs
}

// erasures returns "subject summary" of each audited erasure.
func (p *keeperProject) erasures(t *testing.T) []string {
	t.Helper()
	out := []string{}
	for _, rec := range p.audited(t) {
		if rec.Op != audit.OpEraseProposals {
			continue
		}
		subject := ""
		if rec.Subject != nil {
			subject = entity.FormatStateRef(rec.Subject.ID, entity.Face(rec.Subject.Face))
		}
		raw, err := json.Marshal(rec)
		require.NoError(t, err)
		require.NotContains(t, string(raw), secretTitle)
		out = append(out, subject+" "+rec.Summary)
	}
	slices.Sort(out)
	return out
}

// wait is how long a row must be gone before the sweep erases it.
func (p *keeperProject) wait() time.Duration { return appbuild.ProposalSweepWait(p.svc.Store()) }

func (p *keeperProject) tick(t *testing.T, d time.Duration) proposals.SweepReport {
	t.Helper()
	p.elapsed.Add(int64(d))
	rep, ok, err := appbuild.ProposalSweepTick(
		principal.With(t.Context(), principal.Principal{User: principal.UserRealtime, Tool: principal.ToolRealtime}), p.svc)
	require.NoError(t, err)
	require.True(t, ok, "the worker must have a proposal sweep")
	return rep
}

// TestProposals_FollowTheManager runs each write that the manager reports through
// the production wiring, and looks at what the proposals name after it.
func TestProposals_FollowTheManager(t *testing.T) {
	cases := map[string]struct {
		ops      []string
		write    func(t *testing.T, p *keeperProject)
		held     []string
		erasures []string
	}{
		"delete": {
			ops: []string{"N-1", "N-2"}, held: []string{"N-2"}, erasures: []string{"N-1 changesets=1 cause=delete"},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				_, err := p.svc.EntityManager().DeleteEntity(p.ctx(t), "N-1", true)
				require.NoError(t, err)
			},
		},
		"delete with an owned entity": {
			ops: []string{"N-1", "S-1"}, held: []string{},
			erasures: []string{"N-1 changesets=1 cause=delete", "S-1 changesets=1 cause=delete"},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				key := entity.RelationKey{From: "N-1", Type: "has_step", To: "S-1"}
				_, err := p.svc.Store().CreateRelation(t.Context(), key, nil)
				require.NoError(t, err)
				_, err = p.svc.EntityManager().DeleteEntity(p.ctx(t), "N-1", true)
				require.NoError(t, err)
				_, err = p.svc.Store().GetEntity(t.Context(), mustRef(t, "S-1"))
				require.ErrorIs(t, err, store.ErrNotFound)
			},
		},
		"delete of one content state": {
			ops: []string{"P-1@draft", "P-1@live"}, held: []string{"P-1@live"},
			erasures: []string{"P-1@draft changesets=1 cause=delete"},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				_, err := p.svc.EntityManager().DeleteEntityFace(p.ctx(t), "P-1", "draft", true)
				require.NoError(t, err)
			},
		},
		"soft delete": {
			ops: []string{"N-1"}, held: []string{"N-1"}, erasures: []string{},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				softDelete(t, p, "N-1")
			},
		},
		"undo": {
			ops: []string{"N-1"}, held: []string{"N-1"}, erasures: []string{},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				softDelete(t, p, "N-1")
				_, err := entitymanager.RestoreEntity(p.ctx(t), p.svc.EntityManager(), "N-1")
				require.NoError(t, err)
			},
		},
		"final purge": {
			ops: []string{"N-1"}, held: []string{}, erasures: []string{"N-1 changesets=1 cause=delete"},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				softDelete(t, p, "N-1")
				n, err := entitymanager.PurgeSoftDeleted(p.ctx(t), p.svc.EntityManager(), farFuture())
				require.NoError(t, err)
				require.Equal(t, 1, n)
			},
		},
		"rename": {
			ops: []string{"N-1"}, held: []string{"N-9"}, erasures: []string{},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				_, err := p.svc.EntityManager().RenameEntity(p.ctx(t), "N-1", "N-9", entity.RenameOptions{})
				require.NoError(t, err)
			},
		},
		"conversion": {
			ops: []string{"P-1@draft", "P-1@live"}, held: []string{"A-1@concept", "A-1@final"}, erasures: []string{},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				conv, err := entitymanager.NewConverter(p.svc.EntityManager())
				require.NoError(t, err)
				_, err = conv.Convert(p.ctx(t), entitymanager.ConversionRequest{
					Definition: "page-to-article", SourceID: "P-1", SourceFace: "draft", TargetID: "A-1",
				})
				require.NoError(t, err)
			},
		},
		"conversion that chains the states": {
			ops: []string{"P-1@draft", "P-1@live"}, held: []string{"Q-1@live", "Q-1@old"}, erasures: []string{},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				conv, err := entitymanager.NewConverter(p.svc.EntityManager())
				require.NoError(t, err)
				_, err = conv.Convert(p.ctx(t), entitymanager.ConversionRequest{
					Definition: "page-to-sheet", SourceID: "P-1", SourceFace: "draft", TargetID: "Q-1",
				})
				require.NoError(t, err)
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := newKeeperProject(t)
			for _, id := range []string{"N-1", "N-2"} {
				p.seed(t, "note", id)
			}
			p.seed(t, "step", "S-1")
			p.seed(t, "page", "P-1@draft")
			p.seed(t, "page", "P-1@live")
			for _, address := range tc.ops {
				p.propose(t, patchOf(t, address))
			}
			tc.write(t, p)
			assert.Equal(t, tc.held, p.held(t))
			assert.Equal(t, tc.erasures, p.erasures(t))
			if len(tc.held) == 0 {
				p.requireNoCopies(t)
			}
		})
	}
}

func softDelete(t *testing.T, p *keeperProject, id string) {
	t.Helper()
	_, err := entitymanager.SoftDeleteEntity(p.ctx(t), p.svc.EntityManager(), id)
	require.NoError(t, err)
}

func farFuture() time.Time { return time.Now().AddDate(1, 0, 0) }

// TestProposals_FollowEveryHook reads the hook interfaces, so a new one is a
// decision here and not something the proposals miss.
func TestProposals_FollowEveryHook(t *testing.T) {
	want := map[string]string{
		"EntityRenamed":      "followed",
		"EntityDeleted":      "followed",
		"EntityFaceDeleted":  "followed",
		"FacesMoved":         "followed",
		"EntityCreated":      "nothing: a proposal never follows an id to a new entity, its copy is erased",
		"EntityStateDeleted": "nothing: it also runs on a soft delete, which keeps the copy",
		"EntityPurged":       "nothing: EntityDeleted runs on the same purge",
	}
	file, err := parser.ParseFile(token.NewFileSet(), "../entitymanager/alias_hook.go", nil, 0)
	require.NoError(t, err)
	var methods []string
	ast.Inspect(file, func(n ast.Node) bool {
		if iface, ok := n.(*ast.InterfaceType); ok {
			for _, m := range iface.Methods.List {
				require.NotEmpty(t, m.Names, "an embedded interface needs a look here")
				methods = append(methods, m.Names[0].Name)
			}
		}
		return true
	})
	assert.ElementsMatch(t, slices.Collect(maps.Keys(want)), methods)
}

// TestProposalSweep_LostHook changes the rows below the manager, as when the
// process stopped between the commit and the hook.
func TestProposalSweep_LostHook(t *testing.T) {
	cases := map[string]struct {
		write func(t *testing.T, p *keeperProject)
		held  []string
		// heldWithoutRenames is held on a store that records no renames.
		heldWithoutRenames []string
		erasures           []string
	}{
		"delete": {
			held: []string{"P-1@draft", "P-1@live"}, erasures: []string{"N-1 changesets=1 cause=sweep"},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				_, err := p.svc.Store().DeleteFamily(t.Context(), "N-1", true)
				require.NoError(t, err)
			},
		},
		"rename": {
			held: []string{"N-9", "P-1@draft", "P-1@live"}, heldWithoutRenames: []string{"P-1@draft", "P-1@live"},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				_, err := p.svc.Store().RenameFamily(t.Context(), "N-1", "N-9")
				require.NoError(t, err)
			},
		},
		"rename in case only": {
			held: []string{"P-1@draft", "P-1@live", "n-1"}, erasures: []string{},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				p.respell(t, "N-1", "n-1")
			},
		},
		"moved content state": {
			held: []string{"N-1", "P-1@live"}, erasures: []string{"P-1@draft changesets=1 cause=sweep"},
			write: func(t *testing.T, p *keeperProject) {
				t.Helper()
				_, err := p.svc.Store().DeleteFace(t.Context(), mustRef(t, "P-1@draft"))
				require.NoError(t, err)
				p.seed(t, "page", "P-1@old")
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := newKeeperProject(t)
			for _, row := range [][2]string{{"note", "N-1"}, {"page", "P-1@draft"}, {"page", "P-1@live"}} {
				p.seed(t, row[0], row[1])
				p.propose(t, patchOf(t, row[1]))
			}
			tc.write(t, p)
			p.tick(t, 0)
			assert.Empty(t, p.erasures(t), "one look erases nothing")
			p.tick(t, p.wait())
			if _, ok := p.svc.Store().(store.RetiredIDs); !ok && tc.heldWithoutRenames != nil {
				tc.held = tc.heldWithoutRenames
			}
			assert.Equal(t, tc.held, p.held(t))
			if tc.erasures != nil {
				assert.Equal(t, tc.erasures, p.erasures(t))
			}
		})
	}
}

// TestProposalSweep_WritesAfterTheErasure: an append that planned before the
// delete and stores after it brings the copy back. So does the completion of a
// create whose entity is deleted at once.
func TestProposalSweep_WritesAfterTheErasure(t *testing.T) {
	p := newKeeperProject(t)
	p.seed(t, "note", "N-1")
	first := p.propose(t, patchOf(t, "N-1"), proposalstest.ChosenIDOp("N-5"))
	_, err := p.svc.EntityManager().DeleteEntity(p.ctx(t), "N-1", true)
	require.NoError(t, err)
	p.requireNoCopies(t)

	p.propose(t, patchOf(t, "N-1"))
	who := first.Proposer
	_, err = p.props.Transition(t.Context(), first.ID, who, []proposals.Status{proposals.StatusOpen},
		proposals.StatusSubmitted, first.Expires, p.now())
	require.NoError(t, err)
	claim := proposals.Claim{
		Seqs: []int{2}, By: "alice", Token: "0123456789abcdef0123456789abcdef", Until: p.now().Add(time.Minute),
	}
	_, err = p.props.ClaimOps(t.Context(), first.ID, claim, p.now())
	require.NoError(t, err)
	_, err = p.props.CompleteOps(t.Context(), first.ID, claim.Token,
		[]proposals.Result{{Seq: 2, State: proposals.OpAccepted}}, first.Expires, p.now())
	require.NoError(t, err)
	require.Equal(t, []string{"N-1", "N-5"}, p.held(t))

	p.tick(t, 0)
	p.tick(t, p.wait())
	assert.Empty(t, p.held(t))
	p.requireNoCopies(t)
}

// TestProposalSweep_FilesComeBack: a git branch switch removes the files of rows and
// a switch back restores them, with no write in between. On a store that records
// no renames, the sweep waits a day before it takes them for deleted.
func TestProposalSweep_FilesComeBack(t *testing.T) {
	p := newKeeperProject(t)
	if _, ok := p.svc.Store().(store.RetiredIDs); ok {
		t.Skip("rows of this store leave only by a write")
	}
	p.seed(t, "note", "N-1")
	p.propose(t, patchOf(t, "N-1"))
	saved, err := p.svc.Store().GetEntity(t.Context(), mustRef(t, "N-1"))
	require.NoError(t, err)
	_, err = p.svc.Store().DeleteFamily(t.Context(), "N-1", true)
	require.NoError(t, err)
	p.tick(t, 0)
	p.tick(t, proposals.SecondLook)
	p.tick(t, proposals.SweepInterval)
	assert.Empty(t, p.erasures(t))
	require.NoError(t, p.svc.Store().CreateEntity(t.Context(), saved))
	p.tick(t, proposals.LongLook)
	assert.Equal(t, []string{"N-1"}, p.held(t))

	_, err = p.svc.Store().DeleteFamily(t.Context(), "N-1", true)
	require.NoError(t, err)
	p.tick(t, proposals.SweepInterval)
	p.tick(t, proposals.LongLook)
	assert.Empty(t, p.held(t), "gone for a day")
}

// TestProposalSweep_Keeps pins what is not gone, over several sweeps: a proposed
// new content state, a proposed new entity, a soft-deleted entity, and one that an
// undo brings back between two looks.
func TestProposalSweep_Keeps(t *testing.T) {
	p := newKeeperProject(t)
	for _, id := range []string{"N-1", "N-2"} {
		p.seed(t, "note", id)
		p.propose(t, patchOf(t, id))
	}
	p.seed(t, "page", "P-1@draft")
	added := patchOf(t, "P-1@live")
	added.Kind, added.AddsFace, added.Values[0].Base, added.BaseVersion = proposals.OpCreate, true, nil, ""
	onAdded := patchOf(t, "P-1@live")
	onAdded.Origin = 1
	p.propose(t, added, onAdded, proposalstest.ChosenIDOp("N-7"))
	softDelete(t, p, "N-2")
	_, ok, err := entitymanager.FindSoftDeleted(p.ctx(t), p.svc.EntityManager(), "N-2")
	require.NoError(t, err)
	require.True(t, ok)

	before := make([]proposals.Changeset, len(p.ids))
	for i, id := range p.ids {
		before[i], err = p.props.Get(t.Context(), id, p.now())
		require.NoError(t, err)
	}
	p.tick(t, 0)
	saved, err := p.svc.Store().GetEntity(t.Context(), mustRef(t, "N-1"))
	require.NoError(t, err)
	_, err = p.svc.Store().DeleteFamily(t.Context(), "N-1", true)
	require.NoError(t, err)
	p.tick(t, proposals.SweepInterval)
	require.NoError(t, p.svc.Store().CreateEntity(t.Context(), saved))
	for range 4 {
		p.tick(t, proposals.SweepInterval)
	}
	assert.Empty(t, p.erasures(t))
	for i, id := range p.ids {
		got, err := p.props.Get(t.Context(), id, p.now())
		require.NoError(t, err)
		assert.Equal(t, before[i], got)
	}
}

// readCounter counts the calls of the sweep on the proposal store, and fails the
// test when it reads a changeset.
type readCounter struct {
	proposals.Store
	t     *testing.T
	pages int
}

func (c *readCounter) StoredRefs(ctx context.Context, after entity.Ref, limit int) ([]entity.Ref, error) {
	c.pages++
	return c.Store.StoredRefs(ctx, after, limit)
}

func (c *readCounter) Get(context.Context, string, time.Time) (proposals.Changeset, error) {
	c.t.Error("the sweep read a changeset")
	return proposals.Changeset{}, proposals.ErrNotFound
}

func (c *readCounter) List(
	context.Context, proposals.Filter, proposals.Page, time.Time,
) ([]proposals.Summary, string, error) {
	c.t.Error("the sweep listed changesets")
	return nil, "", nil
}

// TestProposalSweep_Cost pins the reads of one batch, the same for 10 rows as for
// a full page, with every row present and with every row gone.
func TestProposalSweep_Cost(t *testing.T) {
	for _, gone := range []bool{false, true} {
		t.Run(fmt.Sprintf("gone=%v", gone), func(t *testing.T) {
			var reads []map[string]int
			for _, size := range []int{10, proposals.MaxPage - 1} {
				p := newKeeperProject(t)
				var ops []proposals.Op
				for i := range size {
					id := fmt.Sprintf("N-%03d", i)
					if !gone {
						p.seed(t, "note", id)
					}
					ops = append(ops, patchOf(t, id))
				}
				p.propose(t, ops...)
				rows := storetest.NewCounting(p.svc.Store())
				asked, err := appbuild.ProposalRows(rows)
				require.NoError(t, err)
				kept := &readCounter{Store: p.props, t: t}
				sweep, err := proposals.NewSweeper(proposals.SweepDeps{
					Store: kept, Rows: asked, Clock: p.now,
					Erased: func(context.Context, entity.Ref, int) {},
				})
				require.NoError(t, err)
				_, err = sweep.Tick(t.Context())
				require.NoError(t, err)
				assert.Equal(t, 1, kept.pages)
				reads = append(reads, rows.Calls())
			}
			assert.Equal(t, reads[0], reads[1])
			total := 0
			for _, n := range reads[1] {
				total += n
			}
			assert.LessOrEqual(t, total, 4)
		})
	}
}

// signalingStore reports a rename that reaches the proposals.
type signalingStore struct {
	proposals.Store
	renamed chan string
}

func (s *signalingStore) RenameEntity(ctx context.Context, from, to string, now time.Time) error {
	err := s.Store.RenameEntity(ctx, from, to, now)
	if err == nil {
		s.renamed <- from + " " + to
	}
	return err
}

// TestProposalSweep_RunsInTheLeader pins that the realtime worker sweeps as soon as
// it leads.
func TestProposalSweep_RunsInTheLeader(t *testing.T) {
	p := newKeeperProject(t)
	p.seed(t, "note", "N-1")
	p.propose(t, patchOf(t, "N-1"))
	p.respell(t, "N-1", "n-1")
	signal := &signalingStore{Store: p.props, renamed: make(chan string, 1)}
	base, err := appbuild.NewSharedBase(p.svc.Base().Config(),
		appbuild.WithProposals(signal), appbuild.WithBackgroundAutomationJobs(), appbuild.WithClock(p.now))
	require.NoError(t, err)
	svc, err := base.Assemble(p.svc.Store(), p.svc.Searcher(), p.svc.VisibleSearcher(), nil)
	require.NoError(t, err)
	t.Cleanup(svc.CloseAssembly)
	ctx, cancel := context.WithCancel(t.Context())
	done := appbuild.RunRealtimeWorker(ctx, svc)
	select {
	case got := <-signal.renamed:
		assert.Equal(t, "N-1 n-1", got)
	case <-time.After(30 * time.Second):
		t.Error("the leader did not sweep")
	}
	cancel()
	<-done
}

// runWorker runs the realtime worker of p, which leads while lead is set.
func runWorker(t *testing.T, p *keeperProject, lead *atomic.Bool) {
	t.Helper()
	appbuild.LeadOnCue(p.svc, lead, 5*time.Millisecond)
	ctx, cancel := context.WithCancel(t.Context())
	done := appbuild.RunRealtimeWorker(ctx, p.svc)
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

// erasedWithin moves the clock by step, at most steps times, until N-1 has no
// proposals.
func (p *keeperProject) erasedWithin(t *testing.T, step time.Duration, steps int) bool {
	t.Helper()
	for range steps + 1 {
		if within(300*time.Millisecond, func() bool { return len(p.held(t)) == 0 }) {
			return true
		}
		p.elapsed.Add(int64(step))
	}
	return false
}

// within reports whether cond holds before d passes.
func within(d time.Duration, cond func() bool) bool {
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(d)
	for !cond() {
		select {
		case <-deadline:
			return cond()
		case <-tick.C:
		}
	}
	return true
}

// TestProposalSweep_RepeatsInTheLeader pins that the leader sweeps again later,
// not only when it starts to lead.
func TestProposalSweep_RepeatsInTheLeader(t *testing.T) {
	p := newKeeperProject(t)
	p.seed(t, "note", "N-1")
	p.propose(t, patchOf(t, "N-1"))
	var lead atomic.Bool
	lead.Store(true)
	runWorker(t, p, &lead)
	require.Eventually(t, func() bool { return appbuild.Leading(p.svc) }, 30*time.Second, 5*time.Millisecond)
	_, err := p.svc.Store().DeleteFamily(t.Context(), "N-1", true)
	require.NoError(t, err)
	step := max(p.wait(), proposals.SweepInterval)
	assert.True(t, p.erasedWithin(t, step, 3), "the leader did not sweep again")
}

// TestProposalSweep_ForgetsOnANewLead pins that a process that leads again scans at
// once: another process can have led in between.
func TestProposalSweep_ForgetsOnANewLead(t *testing.T) {
	p := newKeeperProject(t)
	if p.wait() >= proposals.SweepInterval {
		t.Skip("the wait is longer than a scan interval here, so the next scan comes first")
	}
	p.seed(t, "note", "N-1")
	p.propose(t, patchOf(t, "N-1"))
	var lead atomic.Bool
	lead.Store(true)
	runWorker(t, p, &lead)
	require.Eventually(t, func() bool { return appbuild.Leading(p.svc) }, 30*time.Second, 5*time.Millisecond)
	lead.Store(false)
	require.Eventually(t, func() bool { return !appbuild.Leading(p.svc) }, 30*time.Second, 5*time.Millisecond)
	_, err := p.svc.Store().DeleteFamily(t.Context(), "N-1", true)
	require.NoError(t, err)
	lead.Store(true)
	require.Eventually(t, func() bool { return appbuild.Leading(p.svc) }, 30*time.Second, 5*time.Millisecond)
	steps := int((proposals.SweepInterval - 2*time.Minute) / time.Minute)
	assert.True(t, p.erasedWithin(t, time.Minute, steps), "the new lead did not scan at once")
}

// TestProposalSweep_KeepsAPendingRename pins that a rename whose hook has not
// run loses no proposals before the wait. A store that records renames lets the
// sweep follow it; on another store the proposals stay on the old id until then.
func TestProposalSweep_KeepsAPendingRename(t *testing.T) {
	p := newKeeperProject(t)
	p.seed(t, "note", "N-1")
	p.propose(t, patchOf(t, "N-1"))
	_, err := p.svc.Store().RenameFamily(t.Context(), "N-1", "N-9")
	require.NoError(t, err)
	p.tick(t, 0)
	p.tick(t, p.wait()-time.Second)
	want := []string{"N-1"}
	if _, ok := p.svc.Store().(store.RetiredIDs); ok {
		want = []string{"N-9"}
	}
	assert.Equal(t, want, p.held(t))
	assert.Empty(t, p.erasures(t))
}

// TestProposalSweep_ConcurrentWrites runs the sweep beside deletes, renames and
// appends. Whatever the order, nothing of a deleted entity is left after it, and the
// entities that stayed keep their proposals.
//
// The clock moves a minute on every read, so a hook still running can seem
// minutes late. A store that records no renames cannot tell a rename with its
// hook in flight from a delete before the wait, so the renames run with the wait
// that production gives the store, and the deletes with [proposals.SecondLook].
func TestProposalSweep_ConcurrentWrites(t *testing.T) {
	for name, renames := range map[string]bool{"deletes": false, "renames": true} {
		t.Run(name, func(t *testing.T) {
			p := newKeeperProject(t)
			wait := proposals.SecondLook
			if renames {
				wait = p.wait()
			}
			concurrentSweep(t, p, wait, renames)
		})
	}
}

// concurrentSweep sweeps with wait beside deletes of N-*, late appends to them
// and, when renames is set, renames of K-* to L-*. It asserts what the
// proposals hold after a last sweep.
func concurrentSweep(t *testing.T, p *keeperProject, wait time.Duration, renames bool) {
	t.Helper()
	const rows = 8
	for i := range rows {
		p.seed(t, "note", fmt.Sprintf("N-%d", i))
		p.seed(t, "note", fmt.Sprintf("K-%d", i))
		p.propose(t, patchOf(t, fmt.Sprintf("N-%d", i)), patchOf(t, fmt.Sprintf("K-%d", i)))
	}
	late := make([]proposals.Op, rows)
	for i := range late {
		late[i] = patchOf(t, fmt.Sprintf("N-%d", i))
	}
	ctx := p.ctx(t)
	base := p.now()
	var mu sync.Mutex
	elapsed := time.Duration(0)
	asked, rowsErr := appbuild.ProposalRows(p.svc.Store())
	require.NoError(t, rowsErr)
	sweep, sweepErr := proposals.NewSweeper(proposals.SweepDeps{
		Store: p.props, Rows: asked, Erased: func(context.Context, entity.Ref, int) {}, Wait: wait,
		Clock: func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			elapsed += proposals.SecondLook
			return base.Add(elapsed)
		},
	})
	require.NoError(t, sweepErr)
	var wg sync.WaitGroup
	for i := range rows {
		wg.Go(func() {
			_, err := p.svc.EntityManager().DeleteEntity(ctx, fmt.Sprintf("N-%d", i), true)
			assert.NoError(t, err)
		})
		if renames {
			wg.Go(func() {
				_, err := p.svc.EntityManager().RenameEntity(ctx, fmt.Sprintf("K-%d", i), fmt.Sprintf("L-%d", i),
					entity.RenameOptions{})
				assert.NoError(t, err)
			})
		}
		wg.Go(func() {
			assert.NoError(t, proposeLate(ctx, p.props, 100+i, late[i], base))
		})
	}
	for range 5 {
		if _, err := sweep.Tick(ctx); err != nil {
			t.Logf("the next tick goes on after this: %v", err)
		}
	}
	wg.Wait()
	sweep.Reset()
	tick := func() {
		_, err := sweep.Tick(ctx)
		require.NoError(t, err)
	}
	tick()
	mu.Lock()
	elapsed += wait
	mu.Unlock()
	tick()
	tick()
	prefix := "K"
	if renames {
		prefix = "L"
	}
	var want []string
	for i := range rows {
		want = append(want, fmt.Sprintf("%s-%d", prefix, i))
	}
	assert.Equal(t, want, p.held(t))
}

// proposeLate stores changeset n with op, also when the entity of op is gone.
func proposeLate(ctx context.Context, st proposals.Store, n int, op proposals.Op, now time.Time) error {
	who := proposals.Proposer{Identity: "late", UserKey: "late"}
	cs, err := st.Create(ctx, proposalstest.NewChangeset(who, n), now)
	if err != nil {
		return err
	}
	_, err = st.Append(ctx, cs.ID, who, cs.Source, cs.Revision, []proposals.Op{op}, now)
	return err
}

func TestProposalKeeper_ForgetUser(t *testing.T) {
	p := newKeeperProject(t)
	keeper := appbuild.ProposalUpkeep(p.svc)
	for i, org := range []string{"", "acme"} {
		key, err := proposer.UserKeyOf(principal.VerifiedFrom("alice", "mcp", principal.Claims{OrgID: org}))
		require.NoError(t, err)
		_, err = p.props.Create(t.Context(),
			proposalstest.NewChangeset(proposals.Proposer{Identity: org + "-id", UserKey: key}, i+1), p.now())
		require.NoError(t, err)
	}
	n, err := keeper.ForgetUser(p.ctx(t), "alice", "acme")
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	n, err = keeper.ForgetUser(p.ctx(t), "alice", "acme")
	require.NoError(t, err)
	assert.Zero(t, n)
	_, err = p.props.Get(t.Context(), "CS-000001", p.now())
	require.NoError(t, err, "the same name in another organization is another user")
	assert.Equal(t, []string{" changesets=1 cause=forget-user"}, p.erasures(t))
	_, err = keeper.ForgetUser(p.ctx(t), "", "")
	require.Error(t, err)
}
