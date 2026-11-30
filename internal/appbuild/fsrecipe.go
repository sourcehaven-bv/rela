//go:build !postgres && !memorybackend

package appbuild

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/app"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// newFS builds the services bundle over markdown files: an
// fsstore rooted at the project paths plus an in-memory bleve search
// index wired as a write observer. This is the per-scenario recipe — it
// owns only the backend choice; [prepare] and [assemble] do the
// build-agnostic work shared by every build.
func newFS(cfg Config, opts ...Option) (*Services, error) {
	base, err := prepare(cfg, opts)
	if err != nil {
		return nil, err
	}
	st, refresh, searcher, closer, err := openFSBackend(context.Background(), base)
	// coverage-ignore-start: defensive: openFSBackend only errors when factory.OpenStore fails, which requires a nil
	// metamodel or fsstore.New
	// failure — unreachable here since prepare already loaded meta from a valid FS/Paths (see the scupper in
	// openFSBackend)
	if err != nil {
		return nil, err
	}
	// coverage-ignore-end
	// nil VisibleSearcher → assemble derives the generic
	// search.NewVisible wrapper (TKT-BA8BSX); only the postgres
	// recipe wires a native implementation.
	return assemble(base, st, searcher, nil, closer, backendOverrides{storeSchema: refresh})
}

// openFSBackend opens the fsstore and the bleve-backed searcher, and
// returns the function that applies a reloaded schema to the store. The bleve
// index is created first and installed as a store observer at open time
// so it receives initial write events; it is then backfilled with
// entities already on disk (the observer is not invoked for those).
//
// A nil index is non-fatal: the store still opens and buildSearcher
// returns an error-Searcher, so read/write paths keep working.
func openFSBackend(
	ctx context.Context, base *SharedBase,
) (store.Store, storeSchemaRefresher, search.Searcher, io.Closer, error) {
	openedAt := time.Now()
	opened := openSearchIndex(base)
	idx := opened.idx

	factory := &app.FSFactory{FS: base.cfg.FS, Paths: base.cfg.Paths}
	tracker := newWriteTracker(opened)
	factory.AddObserver(tracker)
	st, refresh, err := factory.OpenStoreWithSchemaRefresh(base.meta)
	// coverage-ignore-start: defensive: OpenStore only errors on a nil metamodel, NewRootedFS failure (non-empty root),
	// or fsstore.New failure;
	// base.meta was loaded by prepare and the Paths.Root is valid, so this is unreachable with valid inputs
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("open store: %w", err)
	}
	// coverage-ignore-end

	// coverage-ignore-start: defensive: idx is nil only when bleveindex.NewMem failed above, which does not happen in
	// tests, so this error-
	// searcher fallback is unreachable
	if idx == nil {
		return st, refresh, search.ErrSearcher(errors.New("search index not available")), noopCloser{}, nil
	}
	// coverage-ignore-end
	backfillErr := backfillBleve(ctx, idx, st, opened.marker)
	if backfillErr != nil {
		slog.Warn("appbuild: failed to index entities", "error", backfillErr)
	}
	if !opened.persistent {
		return st, refresh, search.New(st, idx), idx, nil
	}
	closer := &persistentIndex{
		Index: idx, st: st, tracker: tracker, marker: opened.marker,
		openedAt: openedAt, trusted: backfillErr == nil,
		stopRels: tracker.watchRelations(st),
	}
	return st, refresh, search.New(st, idx), closer, nil
}

// noopCloser is returned when no closable search resource is held.
type noopCloser struct{}

func (noopCloser) Close() error { return nil } // coverage-ignore: defensive: noopCloser is returned only on the
// idx==nil path (bleveindex.NewMem failure), which is unreachable in tests, so this Close is never invoked in the fs
// build
