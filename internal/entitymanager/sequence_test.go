package entitymanager_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

const sequenceMetaYAML = `version: "1.0"
entities:
  ticket:
    label: Ticket
    id_prefix: "T-"
    id_type: sequential
    properties:
      title: {type: string, required: true}
      number: {type: string, sequence: {format: "INV/{year}/{number:4}", reset: year, time_zone: Europe/Amsterdam}}
      label: {type: string, computed: "(entity.number or '') .. ': ' .. (entity.title or '')"}
  note:
    label: Note
    id_prefix: "N-"
    id_type: sequential
    properties:
      title: {type: string}
copies:
  duplicate:
    from: ticket
    to: new ticket
    fields: {title: "{{new.title}}"}
    guard: {permission: duplicate}
conversions:
  note-to-ticket:
    from: note
    to: ticket
    fields: {title: "{{source.title}}"}
validations:
  - {name: has-number, entity_type: ticket, enforce: write, then: ["number!="]}
  - {name: no-forbidden, entity_type: ticket, enforce: write, when: ["title=forbidden"], then: ["number="]}
`

type sequenceFixture struct {
	st   store.Store
	mgr  *entitymanager.Manager
	meta *metamodel.Metamodel
	now  time.Time
}

func newSequenceFixture(t *testing.T, st store.Store) *sequenceFixture {
	t.Helper()
	meta, err := metamodel.Parse([]byte(sequenceMetaYAML))
	require.NoError(t, err)
	f := &sequenceFixture{st: st, meta: meta, now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	f.mgr, err = entitymanager.New(entitymanager.Deps{
		Store: st, Meta: meta, Templater: nopTemplater{}, Audit: audit.Nop{}, ACL: acl.NopACL{},
		Transitions: transitions.NoTransitions(), FieldGate: entitymanager.AllowAllFieldGate{},
		AnchorGuard: entitymanager.NopAnchorGuard{},
		Copies: entitymanager.CopyDeps{
			Guard:      allowGuard{allow: true},
			ReadGate:   entitymanager.AllowAllCopyReadGate{},
			Visibility: allowAllCopyVisibility(t, st),
		},
		Clock: func() time.Time { return f.now },
	})
	require.NoError(t, err)
	return f
}

func eachSequenceBackend(t *testing.T, fn func(t *testing.T, f *sequenceFixture)) {
	t.Helper()
	for _, b := range concBackends {
		t.Run(b.name, func(t *testing.T) { fn(t, newSequenceFixture(t, b.open(t))) })
	}
}

func (f *sequenceFixture) create(title string) (*entity.Entity, error) {
	e := entity.New("", "ticket")
	if title != "" {
		e.SetString("title", title)
	}
	res, err := f.mgr.CreateEntity(context.Background(), e, entity.CreateOptions{})
	if err != nil {
		return nil, err
	}
	return res.Entity, nil
}

func (f *sequenceFixture) mustCreate(t *testing.T, title string) *entity.Entity {
	t.Helper()
	e, err := f.create(title)
	require.NoError(t, err)
	return e
}

func (f *sequenceFixture) stored(t *testing.T, id string) *entity.Entity {
	t.Helper()
	e, err := f.st.GetEntity(context.Background(), entity.Ref{ID: id})
	require.NoError(t, err)
	return e
}

func (f *sequenceFixture) counts() bool {
	_, ok := f.st.(store.SequenceProvider)
	return ok
}

func TestSequence_CreateNumbersInOrder(t *testing.T) {
	eachSequenceBackend(t, func(t *testing.T, f *sequenceFixture) {
		t.Helper()
		first := f.mustCreate(t, "a")
		assert.Equal(t, "INV/2026/0001", first.GetString("number"))
		stored := f.stored(t, first.ID)
		assert.Equal(t, "INV/2026/0001", stored.GetString("number"))
		assert.Equal(t, "INV/2026/0001: a", stored.GetString("label"), "a computed property sees the number")
		assert.Equal(t, "INV/2026/0002", f.mustCreate(t, "b").GetString("number"))

		f.now = time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)
		assert.Equal(t, "INV/2027/0001", f.mustCreate(t, "c").GetString("number"), "it is 2027 in Amsterdam")
		f.now = f.now.Add(-time.Hour)
		assert.Equal(t, "INV/2026/0003", f.mustCreate(t, "d").GetString("number"))
	})
}

func TestSequence_FailedCreateLeavesNoGap(t *testing.T) {
	eachSequenceBackend(t, func(t *testing.T, f *sequenceFixture) {
		t.Helper()
		first := f.mustCreate(t, "a")
		for _, id := range []string{"bad id/", first.ID} {
			e := entity.New("", "ticket")
			e.SetString("title", "x")
			_, err := f.mgr.CreateEntity(context.Background(), e, entity.CreateOptions{ID: id})
			require.Error(t, err, "id %q", id)
		}
		assert.Equal(t, "INV/2026/0002", f.mustCreate(t, "b").GetString("number"))
	})
}

// lateFailure fails a transaction after everything in it was written.
type lateFailure struct {
	store.Store
	on *bool
}

func (s lateFailure) Tx(ctx context.Context, fn func(store.Store) error) error {
	return s.Store.Tx(ctx, func(view store.Store) error {
		if err := fn(view); err != nil || !*s.on {
			return err
		}
		return errors.New("late failure")
	})
}

func TestSequence_LateFailureLeavesNoGap(t *testing.T) {
	for _, b := range concBackends {
		t.Run(b.name, func(t *testing.T) {
			st := b.open(t)
			if _, ok := st.(store.SequenceProvider); !ok {
				t.Skip("no rollback")
			}
			var on bool
			f := newSequenceFixture(t, lateFailure{st, &on})
			f.mustCreate(t, "a")
			on = true
			_, err := f.create("b")
			require.ErrorContains(t, err, "late failure")
			on = false
			assert.Equal(t, "INV/2026/0002", f.mustCreate(t, "c").GetString("number"))
		})
	}
}

func TestSequence_DeletedNumberDoesNotReturn(t *testing.T) {
	eachSequenceBackend(t, func(t *testing.T, f *sequenceFixture) {
		t.Helper()
		if !f.counts() {
			t.Skip("a store without counters numbers from the stored values")
		}
		f.mustCreate(t, "a")
		last := f.mustCreate(t, "b")
		_, err := f.mgr.DeleteEntity(context.Background(), last.ID, true)
		require.NoError(t, err)
		assert.Equal(t, "INV/2026/0003", f.mustCreate(t, "c").GetString("number"))
	})
}

func TestSequence_ContinuesAfterAnImport(t *testing.T) {
	eachSequenceBackend(t, func(t *testing.T, f *sequenceFixture) {
		t.Helper()
		imported := entity.New("T-900", "ticket")
		imported.SetString("title", "old")
		imported.SetString("number", "INV/2026/0041")
		require.NoError(t, f.st.CreateEntity(context.Background(), imported))
		assert.Equal(t, "INV/2026/0042", f.mustCreate(t, "a").GetString("number"))
	})
}

func TestSequence_ConcurrentCreatesHaveNoGapOrDuplicate(t *testing.T) {
	eachSequenceBackend(t, func(t *testing.T, f *sequenceFixture) {
		t.Helper()
		const n = 16
		numbers := make([]string, n)
		for i, err := range race(n, func(i int) error {
			e, err := f.create(fmt.Sprintf("t%d", i))
			if err == nil {
				numbers[i] = e.GetString("number")
			}
			return err
		}) {
			require.NoError(t, err, "create %d", i)
		}
		slices.Sort(numbers)
		for i, got := range numbers {
			assert.Equal(t, fmt.Sprintf("INV/2026/%04d", i+1), got)
		}
	})
}

func TestSequence_IsReadOnly(t *testing.T) {
	eachSequenceBackend(t, func(t *testing.T, f *sequenceFixture) {
		t.Helper()
		ctx := context.Background()
		refused := func(err error) {
			t.Helper()
			var invalid *entitymanager.ComputedWriteError
			require.ErrorAs(t, err, &invalid)
			assert.Equal(t, []string{"number"}, invalid.Properties)
		}
		own := entity.New("", "ticket")
		own.SetString("title", "x")
		own.SetString("number", "INV/2026/0500")
		_, err := f.mgr.CreateEntity(ctx, own, entity.CreateOptions{})
		refused(err)

		e := f.mustCreate(t, "a")
		_, err = f.mgr.PatchEntity(ctx, e.ID, entity.Patch{Properties: map[string]any{"number": "INV/2026/0500"}})
		refused(err)
		_, err = f.mgr.PatchEntity(ctx, e.ID, entity.Patch{MetaUnset: []string{"number"}})
		refused(err)

		changed := f.stored(t, e.ID)
		changed.SetString("number", "INV/2026/0500")
		_, err = f.mgr.UpdateEntity(ctx, changed)
		refused(err)

		same := f.stored(t, e.ID)
		same.SetString("title", "same")
		_, err = f.mgr.UpdateEntity(ctx, same)
		require.NoError(t, err)

		omitted := f.stored(t, e.ID)
		delete(omitted.Properties, "number")
		omitted.SetString("title", "omitted")
		_, err = f.mgr.UpdateEntity(ctx, omitted)
		require.NoError(t, err)
		got := f.stored(t, e.ID)
		assert.Equal(t, "INV/2026/0001", got.GetString("number"))
		assert.Equal(t, "INV/2026/0001: omitted", got.GetString("label"))
	})
}

func TestSequence_DryRunTakesNoNumber(t *testing.T) {
	eachSequenceBackend(t, func(t *testing.T, f *sequenceFixture) {
		t.Helper()
		e := entity.New("", "ticket")
		e.SetString("title", "x")
		candidate, _, err := f.mgr.ValidateCreate(context.Background(), e, entity.CreateOptions{})
		require.NoError(t, err)
		assert.Empty(t, candidate.GetString("number"))
		assert.Equal(t, "INV/2026/0001", f.mustCreate(t, "a").GetString("number"))
	})
}

func TestSequence_CopyAndConversionGetTheirOwnNumber(t *testing.T) {
	eachSequenceBackend(t, func(t *testing.T, f *sequenceFixture) {
		t.Helper()
		ctx := context.Background()
		source := f.mustCreate(t, "a")
		_, err := f.mgr.CopyState(ctx, entitymanager.CopyRequest{
			Definition: "duplicate", SourceID: source.ID, TargetID: "T-50",
		})
		require.NoError(t, err)
		dup := f.stored(t, "T-50")
		assert.Equal(t, "INV/2026/0002", dup.GetString("number"))
		assert.Equal(t, "INV/2026/0002: a", dup.GetString("label"))

		note := entity.New("N-1", "note")
		note.SetString("title", "n")
		require.NoError(t, f.st.CreateEntity(ctx, note))
		conv, err := entitymanager.NewConverter(f.mgr)
		require.NoError(t, err)
		res, err := conv.Convert(ctx, entitymanager.ConversionRequest{Definition: "note-to-ticket", SourceID: "N-1"})
		require.NoError(t, err)
		assert.Equal(t, "INV/2026/0003", res.Entity.GetString("number"))
		assert.Equal(t, "INV/2026/0004", f.mustCreate(t, "b").GetString("number"))
	})
}

func TestSequence_RestoreKeepsTheLiveNumber(t *testing.T) {
	meta, err := metamodel.Parse([]byte(sequenceMetaYAML))
	require.NoError(t, err)
	snap := map[string]any{"title": "old", "number": "INV/2026/0001"}
	live := &entity.Entity{Type: "ticket", Properties: map[string]any{"number": "INV/2026/0002"}}
	assert.Equal(t, "INV/2026/0002", entitymanager.CarryFileValues(meta, "ticket", snap, live)["number"])
	assert.Equal(t, "INV/2026/0001", entitymanager.CarryFileValues(meta, "ticket", snap, nil)["number"])
	assert.NotContains(t, entitymanager.CarryFileValues(meta, "ticket", snap, &entity.Entity{Type: "ticket"}), "number")
}

// numberThief takes the number of the first create, as an import that
// writes below the manager could between two transactions.
type numberThief struct {
	store.Store
	stolen *int
}

func (s numberThief) Tx(ctx context.Context, fn func(store.Store) error) error {
	return s.Store.Tx(ctx, func(view store.Store) error { return fn(thiefView{view, s.stolen}) })
}

type thiefView struct {
	store.Store
	stolen *int
}

func (v thiefView) CreateEntity(ctx context.Context, e *entity.Entity) error {
	if *v.stolen > 0 && strings.HasPrefix(e.GetString("number"), "INV/") {
		*v.stolen--
		return store.UniquePropertyError{Property: "number"}
	}
	return v.Store.CreateEntity(ctx, e)
}

func TestSequence_CopyIsJudgedWithItsNumber(t *testing.T) {
	eachSequenceBackend(t, func(t *testing.T, f *sequenceFixture) {
		t.Helper()
		ctx := context.Background()
		source := entity.New("T-900", "ticket")
		source.SetString("title", "forbidden")
		require.NoError(t, f.st.CreateEntity(ctx, source))
		_, err := f.mgr.CopyState(ctx, entitymanager.CopyRequest{
			Definition: "duplicate", SourceID: source.ID, TargetID: "T-901",
		})
		var invalid *entitymanager.ValidationError
		require.ErrorAs(t, err, &invalid)
		_, err = f.st.GetEntity(ctx, entity.Ref{ID: "T-901"})
		require.ErrorIs(t, err, store.ErrNotFound)
		assert.Equal(t, "INV/2026/0001", f.mustCreate(t, "a").GetString("number"))
	})
}

func TestSequence_RetriesATakenNumber(t *testing.T) {
	for _, tc := range []struct {
		stolen int
		ok     bool
	}{{1, true}, {3, true}, {1000, false}} {
		t.Run(strconv.Itoa(tc.stolen), func(t *testing.T) {
			f := newSequenceFixture(t, numberThief{concBackends[0].open(t), &tc.stolen})
			e, err := f.create("a")
			if !tc.ok {
				var invalid *entitymanager.ValidationError
				require.ErrorAs(t, err, &invalid)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "INV/2026/0001", e.GetString("number"))
		})
	}
}

func TestApply_AssignsSequenceNumbers(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		step := func(title string) entitymanager.ChangeOp {
			return entitymanager.ChangeOp{
				Kind: entitymanager.ChangeCreate, Type: "step", Values: map[string]any{"title": title},
			}
		}
		f.propose(t, step("never applied"))
		ops := f.propose(t, step("a"), step("b"))
		assert.Equal(t, []string{"applied", "applied"}, f.mustApply(t, ops))
		assert.Equal(t, "ST-001", f.get(t, ops[0].Ref).Properties["number"])
		assert.Equal(t, "ST-002", f.get(t, ops[1].Ref).Properties["number"])
	})
}
