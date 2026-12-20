package fsstore_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/search"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/storage/storagetest"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/fsstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

func factory(t *testing.T) store.Store {
	t.Helper()
	s, err := fsstore.New(newConfig(storage.NewMemFS()))
	require.NoError(t, err)
	return s
}

func fuzzFactory() store.Store {
	s, err := fsstore.New(newConfig(storage.NewMemFS()))
	if err != nil {
		panic(err)
	}
	return s
}

func searchFactory(t *testing.T) (store.Store, search.Searcher) {
	t.Helper()
	idx := search.NewLinearSearch()
	cfg := newConfig(storage.NewMemFS())
	cfg.Observers = []store.EntityObserver{idx}
	s, err := fsstore.New(cfg)
	require.NoError(t, err)
	return s, search.New(s, idx)
}

// visibleSearchFactory derives the generic scope-filtering wrapper from
// the same store+searcher pair, per the TKT-BA8BSX wiring rule: simple
// backends get search.NewVisible, smart backends implement natively.
func visibleSearchFactory(t *testing.T) (store.Store, search.Searcher, search.VisibleSearcher) {
	t.Helper()
	s, searcher := searchFactory(t)
	v, err := search.NewVisible(searcher, s)
	require.NoError(t, err)
	return s, searcher, v
}

func TestConformance(t *testing.T) {
	storetest.RunAll(t, factory, searchFactory, visibleSearchFactory, storetest.Capabilities{
		ElementRanges: storetest.NaiveElementRanges,
		Attachments:   true,
		SoftDelete:    true,
		FamilyReplace: true,
		Observers: func(t *testing.T, obs ...store.EntityObserver) store.Store {
			t.Helper()
			cfg := newConfig(storage.NewMemFS())
			cfg.Observers = obs
			s, err := fsstore.New(cfg)
			require.NoError(t, err)
			return s
		},
	})
}

// TestConformance_CaseInsensitiveDisk runs the suite on a disk where names
// that differ only in case are one file, as on macOS and Windows
// (BUG-XU5O0WO). MemFS distinguishes case, so the run above cannot see a
// write path that removes a file it just wrote under a case variant.
func TestConformance_CaseInsensitiveDisk(t *testing.T) {
	open := func(t *testing.T, obs ...store.EntityObserver) store.Store {
		t.Helper()
		fsys := storage.NewSafeFS(storagetest.NewCaseInsensitiveFS(storage.NewMemFS()))
		rooted, err := rooted.New(fsys, "/")
		require.NoError(t, err)
		cfg := newConfig(storage.NewMemFS())
		cfg.FS = fsys
		cfg.Rooted = rooted
		cfg.Observers = obs
		s, err := fsstore.New(cfg)
		require.NoError(t, err)
		return s
	}
	searchOpen := func(t *testing.T) (store.Store, search.Searcher) {
		t.Helper()
		idx := search.NewLinearSearch()
		s := open(t, idx)
		return s, search.New(s, idx)
	}
	visibleOpen := func(t *testing.T) (store.Store, search.Searcher, search.VisibleSearcher) {
		t.Helper()
		s, searcher := searchOpen(t)
		v, err := search.NewVisible(searcher, s)
		require.NoError(t, err)
		return s, searcher, v
	}
	storetest.RunAll(t, func(t *testing.T) store.Store { t.Helper(); return open(t) }, searchOpen, visibleOpen,
		storetest.Capabilities{
			ElementRanges: storetest.NaiveElementRanges,
			Attachments:   true,
			SoftDelete:    true,
			FamilyReplace: true,
			Observers:     open,
		})
}

func FuzzRelationKeyCollision(f *testing.F) {
	storetest.FuzzRelationKeyCollision(f, fuzzFactory)
}

func FuzzAttachmentKeyCollision(f *testing.F) {
	storetest.FuzzAttachmentKeyCollision(f, fuzzFactory)
}

func FuzzRenameKeyCollapse(f *testing.F) {
	storetest.FuzzRenameKeyCollapse(f, fuzzFactory)
}

func FuzzConcurrentOps(f *testing.F) {
	storetest.FuzzConcurrentOps(f, fuzzFactory)
}

func FuzzCloneNestedValues(f *testing.F) {
	storetest.FuzzCloneNestedValues(f, fuzzFactory)
}

func FuzzPropertyValuesTypeZoo(f *testing.F) {
	storetest.FuzzPropertyValuesTypeZoo(f, fuzzFactory)
}

// TestTxStress runs the shared mixed-workload soak (watchdogged deadlock
// detection + lost-update and pair-atomicity invariants) against fsstore.
// Duration 2s by default; RELA_STRESS_SECONDS extends it for local shakes.
func TestTxStress(t *testing.T) {
	storetest.RunTxStressTest(t, factory)
}
