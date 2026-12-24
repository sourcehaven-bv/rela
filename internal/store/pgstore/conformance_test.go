package pgstore_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

// Conformance: pgstore must satisfy the full store.Store contract. The factory
// and searchFactory live in testdb_test.go (they provision an isolated schema
// per call). The whole suite is skipped when RELA_TEST_DATABASE_URL is unset.
//
// The suites run with a two-row iterator page, so every listing the
// conformance fixtures make crosses page boundaries (BUG-9TGOH1).
func TestConformance(t *testing.T) {
	pgstore.SetIteratorPageSizeForTest(t, 2)
	storetest.RunAll(t, factory, searchFactory, visibleSearchFactory, storetest.Capabilities{
		SoftDelete:    true,
		FamilyReplace: true,
		Observers: func(t *testing.T, obs ...store.EntityObserver) store.Store {
			t.Helper()
			opts := make([]pgstore.Option, 0, len(obs))
			for _, o := range obs {
				opts = append(opts, pgstore.WithObserver(o))
			}
			s, err := pgstore.New(newScopedPool(t), opts...)
			require.NoError(t, err)
			t.Cleanup(func() { _ = s.Close() })
			return s
		},
		Attachments: true,
		// pgstore meets the strong Tx contract: rollback on error, events
		// withheld until commit (DEC-8UIL0). sqlitestore does too; fsstore and
		// memstore deliberately do not.
		TxRollback: true,
		RetiredIDs: true,
		Sequences:  true,
		// Versioning was pgstore's alone until sqlitestore implemented it
		// (TKT-4NU9ZD), which is what moved the contract into storetest.
		// Declaring it here is the point of that move: the suite now states
		// what a caller may rely on, and BOTH backends answer to it rather
		// than each describing whatever it happens to do.
		Versioning:  true,
		VersionTags: true,
		ReadInstant: true,
		SweepNow: func(t *testing.T, s store.Store) {
			t.Helper()
			require.NoError(t, s.(*pgstore.Store).SweepNow(t.Context(),
				stubProvider{hash: "schema-1", json: []byte(`{"v":1}`)},
				store.SweepConfig{Idle: time.Nanosecond, MaxStaleness: time.Hour, Batch: 100}))
		},
		StoredElements: func(t *testing.T, s store.Store) []storetest.StoredElement {
			t.Helper()
			els, err := pgstore.StoredElementsForTest(t.Context(), s.(*pgstore.Store))
			require.NoError(t, err)
			return els
		},
		ElementRanges: elementRanges,
	})
}

// elementRanges is the native element range reader over s.
func elementRanges(t *testing.T, s store.Store) storetest.ElementRanger {
	t.Helper()
	g, err := pgstore.NewElementRanges(s.(*pgstore.Store))
	require.NoError(t, err)
	return g
}

func TestElementRangeDifferential(t *testing.T) {
	storetest.RunElementRangeDifferential(t, factory, elementRanges, nil)
}

func TestGraphDifferential(t *testing.T) {
	pgstore.SetIteratorPageSizeForTest(t, 2)
	storetest.RunGraphDifferential(t, factory)
}

// TestFieldScopeConformance runs the field-scope suite a second time. RunAll
// already runs it at the default page size, where every fixture fits on one
// page. This run uses two-row pages, so the Go field check drops rows on
// page edges and the keyset paging must refill the page until the limit
// counts visible hits only.
func TestFieldScopeConformance(t *testing.T) {
	pgstore.SetIteratorPageSizeForTest(t, 2)
	storetest.RunFieldScopeSearchTests(t, visibleSearchFactory)
}

func FuzzRelationKeyCollision(f *testing.F) {
	storetest.FuzzRelationKeyCollision(f, fuzzFactory(f))
}

func FuzzAttachmentKeyCollision(f *testing.F) {
	storetest.FuzzAttachmentKeyCollision(f, fuzzFactory(f))
}

func FuzzRenameKeyCollapse(f *testing.F) {
	storetest.FuzzRenameKeyCollapse(f, fuzzFactory(f))
}

func FuzzConcurrentOps(f *testing.F) {
	storetest.FuzzConcurrentOps(f, fuzzFactory(f))
}

func FuzzCloneNestedValues(f *testing.F) {
	storetest.FuzzCloneNestedValues(f, fuzzFactory(f))
}

func FuzzPropertyValuesTypeZoo(f *testing.F) {
	storetest.FuzzPropertyValuesTypeZoo(f, fuzzFactory(f))
}
