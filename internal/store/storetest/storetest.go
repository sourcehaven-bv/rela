// Package storetest provides a conformance test suite for store.Store
// implementations. Each implementation wires the suite via a Factory
// function that returns a fresh, empty store.
package storetest

import (
	"context"
	"iter"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Factory returns a fresh, empty store for each test.
type Factory func(t *testing.T) store.Store

// SearchFactory returns a fresh store and its associated searcher for each test.
// The store is used for seeding data; the searcher is used for queries.
type SearchFactory func(t *testing.T) (store.Store, search.Searcher)

// Capabilities declares which optional Store features an implementation
// supports. Conformance tests gate optional sections on these flags so
// implementations that omit a feature (e.g. attachments) can still run
// the rest of the suite.
type Capabilities struct {
	// ElementRanges builds the backend's element range reader
	// (TKT-IQU106C). Every backend has one, so RunAll FAILS when it is nil
	// rather than skipping [RunElementRangeTests].
	ElementRanges ElementRangesFunc

	// Attachments indicates whether the store implements
	// AttachmentManager. When false, attachment-related conformance
	// tests are skipped.
	Attachments bool

	// Observers builds a store with observers registered, for
	// [RunObserverTests]. Nil skips that suite — but every production backend
	// supports observers, so nil is only right for a store that genuinely
	// has none.
	Observers ObserverFactory

	// TxRollback declares that the backend provides the STRONG Tx contract
	// (DEC-8UIL0): an error from fn discards the transaction's writes, and no
	// events are delivered until commit. Setting it runs RunTxRollbackTests as
	// part of RunAll.
	//
	// This is a claim the backend makes about itself, and stating it here is
	// the point. Before TKT-8TJ2WN the rollback suite was reachable only by
	// calling RunTxRollbackTests separately, so forgetting that call produced
	// silence — identical to fsstore and memstore, which omit the strong
	// contract deliberately (they cannot promise crash atomicity either).
	// A backend that HAS rollback and forgets to say so gets no coverage of
	// its most safety-critical behavior and no warning that it is missing.
	TxRollback bool

	// Versioning declares that the backend implements the content-versioning
	// capability bundle ([store.VersionServiceProvider] yielding a
	// [store.VersionService]). Setting it runs [RunVersionTests] as part of
	// RunAll.
	//
	// Declared rather than sniffed, for the same reason as TxRollback: a type
	// assertion would silently pass for a backend that implements the
	// interface incorrectly or partially, and silently SKIP for one that meant
	// to. The flag makes the claim explicit and the suite then holds it to it.
	Versioning bool

	// SweepNow runs one version-sweep tick on s synchronously, treating every
	// row as settled. Required when Versioning is set: who a swept create or
	// update is attributed to is contract, not mechanism, and a backend whose
	// sweep cannot be driven cannot show it keeps that contract (BUG-07DNNY).
	// Its batch must be smaller than the backlog [RunSweepBacklogTests] seeds.
	SweepNow func(t *testing.T, s store.Store)

	// VersionTags declares that the backend's version service is a
	// [store.VersionTaggerProvider]. Setting it runs [RunVersionTagTests],
	// which needs Versioning and SweepNow too.
	VersionTags bool

	// ReadInstant declares that the backend answers point-in-time reads
	// ([store.InstantReader]). Setting it runs [RunInstantTests], which needs
	// Versioning and SweepNow too. Leaving it unset runs
	// [RunInstantUnsupportedTests], so a backend without the capability is
	// held to refusing an instant.
	ReadInstant bool

	// SoftDelete declares that the backend implements
	// [store.SoftDeleteProvider]. Setting it runs [RunSoftDeleteTests], which
	// fails rather than skips when the capability is missing.
	SoftDelete bool

	// FamilyReplace declares that the backend implements
	// [store.FamilyReplacer] (entity type conversion). Setting it runs
	// [RunFamilyReplaceTests], which fails rather than skips when the
	// capability is missing.
	FamilyReplace bool

	// RetiredIDs declares that the backend implements [store.RetiredIDs]: a
	// rename retires the old id, which then resolves to its successor and
	// stays reserved. Without it the backend rewrites mention text on a
	// rename instead. [RunRetiredIDTests] checks the declaration either way.
	RetiredIDs bool

	// Sequences declares that the backend implements
	// [store.SequenceProvider], so a number given out does not return
	// (TKT-YGCBXGR).
	Sequences bool

	// StoredElements reads the reconciliation elements the backend stores on
	// its rows (TKT-1G2XR1R). Setting it runs [RunElementTests]. Backends
	// that compute elements on read leave it nil.
	StoredElements StoredElementsFunc
}

func ctx() context.Context { return context.Background() }

// seedEntities populates a store with a standard set of entities.
func seedEntities(t *testing.T, s store.Store) {
	t.Helper()
	for _, e := range []*entity.Entity{
		func() *entity.Entity {
			e := entity.New("FEAT-001", "feature")
			e.SetString("title", "Login")
			e.SetString("status", "open")
			return e
		}(),
		func() *entity.Entity {
			e := entity.New("FEAT-002", "feature")
			e.SetString("title", "Logout")
			e.SetString("status", "done")
			return e
		}(),
		func() *entity.Entity {
			e := entity.New("FEAT-013", "feature")
			e.SetString("title", "Dashboard")
			e.SetString("status", "open")
			return e
		}(),
		func() *entity.Entity {
			e := entity.New("REQ-001", "requirement")
			e.SetString("title", "Must authenticate")
			e.SetString("status", "open")
			return e
		}(),
	} {
		require.NoError(t, s.CreateEntity(ctx(), e))
	}
}

// seedSearchData populates a store with entities suited for search tests.
func seedSearchData(t *testing.T, s store.Store) {
	t.Helper()
	for _, e := range []*entity.Entity{
		func() *entity.Entity {
			e := entity.New("FEAT-001", "feature")
			e.SetString("title", "User Login")
			e.SetString("status", "open")
			e.SetString("priority", "high")
			return e
		}(),
		func() *entity.Entity {
			e := entity.New("FEAT-002", "feature")
			e.SetString("title", "User Logout")
			e.SetString("status", "done")
			e.SetString("priority", "low")
			return e
		}(),
		func() *entity.Entity {
			e := entity.New("REQ-001", "requirement")
			e.SetString("title", "Authentication Required")
			e.SetString("status", "open")
			e.Content = "All users must login before accessing the system"
			return e
		}(),
	} {
		require.NoError(t, s.CreateEntity(ctx(), e))
	}
}

// collectIter drains an entity iterator into a slice.
func collectIter(t *testing.T, it iter.Seq2[*entity.Entity, error]) []*entity.Entity {
	t.Helper()
	var results []*entity.Entity
	for e, err := range it {
		require.NoError(t, err)
		results = append(results, e)
	}
	return results
}

// collectHits drains a search hit iterator into a slice.
func collectHits(t *testing.T, it iter.Seq2[search.Hit, error]) []search.Hit {
	t.Helper()
	var results []search.Hit
	for h, err := range it {
		require.NoError(t, err)
		results = append(results, h)
	}
	return results
}

// searchError drains a search iterator and returns the first error it
// yields (nil if the search succeeded). Used by conformance cases that
// assert a query is rejected rather than asserting on hits.
func searchError(it iter.Seq2[search.Hit, error]) error {
	for _, err := range it {
		if err != nil {
			return err
		}
	}
	return nil
}

// countRelations counts relations matching a query.
func countRelations(t *testing.T, s store.Store) int {
	t.Helper()
	n := 0
	for _, err := range s.ListRelations(ctx(), store.RelationQuery{}) {
		require.NoError(t, err)
		n++
	}
	return n
}

// RunAll runs the full conformance suite.
// The optional SearchFactory is used for search tests; if nil, search tests are skipped.
// The optional VisibleSearchFactory is used for ACL-scoped search tests; if nil, they are skipped.
// Capabilities gates optional feature tests (e.g. attachments).
func RunAll(t *testing.T, f Factory, sf SearchFactory, vsf VisibleSearchFactory, caps Capabilities) {
	t.Run("Entity", func(t *testing.T) { RunEntityTests(t, f) })
	t.Run("DecimalText", func(t *testing.T) { RunDecimalTextTests(t, f) })
	t.Run("CAS", func(t *testing.T) { RunCASTests(t, f) })
	t.Run("Header", func(t *testing.T) { RunHeaderTests(t, f) })
	t.Run("HeaderPage", func(t *testing.T) { RunHeaderPageTests(t, f) })
	t.Run("BulkMigrate", func(t *testing.T) { RunBulkMigrateTests(t, f) })
	t.Run("Relation", func(t *testing.T) { RunRelationTests(t, f) })
	t.Run("Query", func(t *testing.T) { RunQueryTests(t, f) })
	t.Run("GraphQuery", func(t *testing.T) { RunGraphQueryTests(t, f) })
	t.Run("GraphCond", func(t *testing.T) { RunGraphCondTests(t, f) })
	t.Run("EndpointMatch", func(t *testing.T) { RunEndpointMatchTests(t, f) })
	t.Run("EndpointGate", func(t *testing.T) { RunEndpointGateTests(t, f) })
	t.Run("EdgeProps", func(t *testing.T) { RunEdgePropsTests(t, f) })
	t.Run("Related", func(t *testing.T) { RunRelatedTests(t, f) })
	t.Run("Rollup", func(t *testing.T) { RunRollupTests(t, f) })
	t.Run("ElementRange", func(t *testing.T) {
		require.NotNil(t, caps.ElementRanges, "every backend has an element range reader; set Capabilities.ElementRanges")
		RunElementRangeTests(t, f, caps.ElementRanges)
	})
	t.Run("GraphHeaders", func(t *testing.T) { RunGraphHeaderTests(t, f) })
	t.Run("GraphPaging", func(t *testing.T) { RunGraphPagingTests(t, f) })
	t.Run("GraphPosition", func(t *testing.T) { RunGraphPositionTests(t, f) })
	t.Run("GraphGroup", func(t *testing.T) { RunGraphGroupTests(t, f) })
	t.Run("Pagination", func(t *testing.T) { RunPaginationTests(t, f) })
	if sf != nil {
		t.Run("Search", func(t *testing.T) { RunSearchTests(t, sf) })
	}
	if vsf != nil {
		t.Run("VisibleSearch", func(t *testing.T) { RunVisibleSearchTests(t, vsf) })
	}
	if caps.Attachments {
		t.Run("Attachment", func(t *testing.T) { RunAttachmentTests(t, f) })
	}
	t.Run("States", func(t *testing.T) { RunStateTests(t, f) })
	t.Run("Address", func(t *testing.T) { RunAddressTests(t, f) })
	t.Run("Family", func(t *testing.T) { RunFamilyTests(t, f) })
	// World resolution is part of the store contract, not an optional
	// capability: every backend resolves an InWorld selection (TKT-WAV8XP).
	t.Run("Worlds", func(t *testing.T) { RunWorldTests(t, f) })
	t.Run("FaceSelection", func(t *testing.T) { RunFaceSelectionTests(t, f) })
	t.Run("MatchingFaces", func(t *testing.T) { RunMatchingFacesTests(t, f) })
	if caps.Observers != nil {
		t.Run("Observers", func(t *testing.T) { RunObserverTests(t, caps.Observers) })
	}
	t.Run("Watcher", func(t *testing.T) { RunWatcherTests(t, f) })
	t.Run("Validation", func(t *testing.T) { RunValidationTests(t, f) })
	t.Run("Freshness", func(t *testing.T) { RunFreshnessTests(t, f) })
	t.Run("Tx", func(t *testing.T) { RunTxTests(t, f) })
	t.Run("IteratorNesting", func(t *testing.T) { RunIteratorNestingTests(t, f, vsf) })
	t.Run("Mentions", func(t *testing.T) { RunMentionTests(t, f) })
	t.Run("RetiredIDs", func(t *testing.T) { RunRetiredIDTests(t, f, caps.RetiredIDs) })
	t.Run("Sequences", func(t *testing.T) { RunSequenceTests(t, f, caps.Sequences) })

	// The transaction tier is declared, not inferred. RunTxRollbackTests used
	// to be reachable only by calling it separately, so a backend with genuine
	// rollback whose author forgot the extra call got zero coverage and no
	// warning — indistinguishable from a backend that deliberately omits it.
	if caps.TxRollback {
		t.Run("TxRollback", func(t *testing.T) { RunTxRollbackTests(t, f) })
		t.Run("MentionRollback", func(t *testing.T) { RunMentionRollbackTests(t, f) })
	}
	// Versioning is declared for the same reason, and the suite is stricter
	// about it: it FAILS rather than skips when the capability is missing, so
	// a backend cannot claim the tier and quietly not have it.
	if caps.Versioning {
		t.Run("Version", func(t *testing.T) { RunVersionTests(t, f) })
		t.Run("SweepAttribution", func(t *testing.T) {
			require.NotNil(t, caps.SweepNow,
				"store declared Capabilities.Versioning but no Capabilities.SweepNow driver")
			RunSweepAttributionTests(t, f, caps.SweepNow)
		})
		t.Run("SweepBacklog", func(t *testing.T) {
			require.NotNil(t, caps.SweepNow,
				"store declared Capabilities.Versioning but no Capabilities.SweepNow driver")
			RunSweepBacklogTests(t, f, caps.SweepNow)
		})
		t.Run("SweepOrigin", func(t *testing.T) {
			require.NotNil(t, caps.SweepNow,
				"store declared Capabilities.Versioning but no Capabilities.SweepNow driver")
			RunSweepOriginTests(t, f, caps.SweepNow)
		})
		t.Run("SweepProposal", func(t *testing.T) {
			require.NotNil(t, caps.SweepNow,
				"store declared Capabilities.Versioning but no Capabilities.SweepNow driver")
			RunSweepProposalTests(t, f, caps.SweepNow)
		})
	}
	t.Run("ReadInstant", func(t *testing.T) {
		if !caps.ReadInstant {
			RunInstantUnsupportedTests(t, f)
			return
		}
		require.True(t, caps.Versioning, "store declared Capabilities.ReadInstant without Versioning")
		require.NotNil(t, caps.SweepNow, "store declared Capabilities.ReadInstant but no SweepNow driver")
		RunInstantTests(t, f, caps.SweepNow)
	})
	if caps.VersionTags {
		t.Run("VersionTags", func(t *testing.T) {
			require.True(t, caps.Versioning, "store declared Capabilities.VersionTags without Versioning")
			require.NotNil(t, caps.SweepNow, "store declared Capabilities.VersionTags but no SweepNow driver")
			RunVersionTagTests(t, f, caps.SweepNow)
		})
	}
	if caps.SoftDelete {
		t.Run("SoftDelete", func(t *testing.T) { RunSoftDeleteTests(t, f, sf, caps.Attachments) })
	}
	if caps.FamilyReplace {
		t.Run("FamilyReplace", func(t *testing.T) { RunFamilyReplaceTests(t, f, caps) })
	}
	if caps.StoredElements != nil {
		t.Run("Elements", func(t *testing.T) { RunElementTests(t, f, caps.StoredElements, caps) })
	}
}
