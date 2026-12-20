// Package app provides factories that construct the concrete services
// needed by each rela entry point (cli, data-entry server, desktop,
// MCP). Today that is a single factory: FSFactory, which opens an
// fsstore rooted at a project directory.
package app

import (
	"errors"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/fsstore"
)

// FSFactory is a store.Factory that opens filesystem-backed stores
// (fsstore) rooted at the given project paths. Each OpenStore call
// returns a fresh, independent store — callers that want a single
// long-lived store should open it once and keep it alive.
//
// Observers (set via [FSFactory.AddObserver]) are forwarded to
// [fsstore.Config.Observers] when the store is opened: each observer
// is notified synchronously on entity writes (create / update /
// delete / rename). This is the hook used by derived state (e.g.
// search indexes) to stay current; it is NOT invoked for entities
// already on disk when the store is first opened, so callers that
// need an initial snapshot must iterate the store after OpenStore
// returns and feed their observer manually.
type FSFactory struct {
	FS    storage.FS
	Paths *project.Context

	// ReadOnly opens the store over a [storage.ReadOnlyFS], so opening,
	// reading and closing leave the project directory byte-identical. Every
	// write through the store fails.
	ReadOnly bool

	observers []store.EntityObserver
}

// AddObserver registers an entity observer that the next OpenStore
// call will hook into the resulting store. Safe to call repeatedly;
// each observer is invoked exactly once per write event.
func (f *FSFactory) AddObserver(o store.EntityObserver) {
	if o == nil {
		return
	}
	f.observers = append(f.observers, o)
}

// compile-time interface check
var _ store.Factory = (*FSFactory)(nil)

// OpenStore constructs a new fsstore rooted at the project directory.
// Files on disk are plain bytes; confidentiality at the sync boundary
// is the responsibility of git-crypt (or an equivalent tool) rather
// than this process.
//
// meta must be non-nil and declare at least one entity type — fsstore
// rejects an empty Schemas map.
func (f *FSFactory) OpenStore(meta *metamodel.Metamodel) (store.Store, error) {
	st, err := f.open(meta)
	if err != nil {
		return nil, err
	}
	return st, nil
}

// OpenStoreWithSchemaRefresh is [FSFactory.OpenStore] that also returns a
// function which applies a reloaded metamodel's entity types to the open
// store. A host that rebuilds its services against the same store on a
// schema change calls it, so the store writes the types the new schema
// declares (see [fsstore.FSStore.SetSchemas]).
func (f *FSFactory) OpenStoreWithSchemaRefresh(
	meta *metamodel.Metamodel,
) (store.Store, func(*metamodel.Metamodel) error, error) {
	st, err := f.open(meta)
	if err != nil {
		return nil, nil, err
	}
	refresh := func(m *metamodel.Metamodel) error {
		if m == nil {
			return errors.New("app: schema refresh requires a non-nil metamodel")
		}
		return st.SetSchemas(buildSchemas(m))
	}
	return st, refresh, nil
}

// open constructs the fsstore both OpenStore variants return.
func (f *FSFactory) open(meta *metamodel.Metamodel) (*fsstore.FSStore, error) {
	if meta == nil {
		return nil, errors.New("app: FSFactory requires a non-nil metamodel")
	}
	fsys := f.FS
	if f.ReadOnly {
		ro, err := storage.NewReadOnlyFS(fsys)
		if err != nil {
			return nil, fmt.Errorf("app: read-only fs for fsstore: %w", err)
		}
		fsys = ro
	}
	rooted, err := rooted.New(fsys, f.Paths.Root)
	if err != nil {
		return nil, fmt.Errorf("app: rooted fs for fsstore: %w", err)
	}
	return fsstore.New(fsstore.Config{
		FS:             fsys,
		Rooted:         rooted,
		EntitiesKey:    "entities",
		RelationsKey:   "relations",
		AttachmentsKey: project.AttachmentsDir,
		CacheKey:       storeCacheKey,
		Schemas:        buildSchemas(meta),
		Observers:      f.observers,
	})
}

// storeCacheKey is the directory, relative to the project root, that holds
// the store's pending deletes and mention index.
const storeCacheKey = ".rela"

// buildSchemas translates metamodel entity-type definitions into the
// store-facing EntityTypeSchema map used by fsstore. Plural is always
// resolved here (via GetPlural) so fsstore can rely on it being
// non-empty and skip the trim-trailing-"s" guesswork at call time.
func buildSchemas(meta *metamodel.Metamodel) map[string]store.EntityTypeSchema {
	if meta == nil {
		return nil
	}
	out := make(map[string]store.EntityTypeSchema, len(meta.Entities))
	for name, et := range meta.Entities {
		out[name] = store.EntityTypeSchema{
			Plural:        et.GetPlural(name),
			PropertyOrder: et.PropertyOrder,
		}
	}
	return out
}
