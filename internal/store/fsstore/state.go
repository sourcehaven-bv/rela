package fsstore

import (
	"sync"

	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// state is the index of a [FSStore], the lock that guards it, and the
// files it describes. The read views, [writer], [softDeleter],
// [schemaReload] and [externalWatcher] share one state by pointer and take
// mu themselves. [opener] fills it before the store is shared.
type state struct {
	// rooted is the validated-key I/O surface. Every read, write,
	// directory op, and remove that operates on files under the
	// project root flows through it — the rooted.FS.resolve() barrier
	// sits between callers and the underlying FS.
	rooted *rooted.FS

	// layout resolves file keys, plural directory names, and property
	// order from the path/key/schema configuration. Its schemas change
	// only through SetSchemas.
	layout fileLayout

	// codec reads and writes entity/relation markdown files (including
	// git-crypt inaccessible-shell handling).
	codec mdCodec

	// cacheKey is the root-relative forward-slash key of the cache directory.
	cacheKey string

	// in-memory index
	mu            sync.RWMutex
	entities      map[string]entityMeta
	entityOrder   []string
	relations     map[string]relationMeta // key (from--type--to) → meta
	relationOrder []string
	// attach is the attachment subtree; its index is guarded by mu.
	attach *attachmentFiles
	// marked holds the soft-deleted families, out of the index above (see
	// softdelete.go). Nil until the first mark.
	marked map[string]*fsMarked
	// mentions is the backlink index (see mentions.go). Empty until the
	// first MentionSources call builds it.
	mentions mentionIndex

	// observers notified synchronously on entity writes
	observers []store.EntityObserver

	// event subscribers
	subscribers map[int]chan store.Event
	nextSubID   int

	// echoes tracks the hash of bytes most recently written by
	// this store so the external-change watcher can distinguish
	// its own writes (self-echoes) from genuine external edits.
	// Fed by the FS's post-write observer (installed in New) with
	// the bytes that landed on disk.
	echoes *echoTracker
}

// reads holds the reads, which never take txMu. [FSStore] and the view of a
// Tx both embed it.
type reads struct {
	graphReads
	attachmentReads
	lifecycle
}

func newReads(st *state, w *externalWatcher) reads {
	return reads{
		graphReads:      graphReads{entityReads{st}, relationReads{st}},
		attachmentReads: attachmentReads{st},
		lifecycle:       lifecycle{state: st, watcher: w},
	}
}

type (
	// entityReads implements [store.EntityReader] and [store.MentionIndex].
	entityReads struct{ *state }

	// relationReads implements [store.RelationReader].
	relationReads struct{ *state }

	// graphReads implements [store.GraphQueryer] on top of the entity and
	// relation reads, which the naive query runs on.
	graphReads struct {
		entityReads
		relationReads
	}

	// attachmentReads is the read half of [store.AttachmentManager].
	attachmentReads struct{ *state }

	// lifecycle implements [store.Watcher], [store.Freshness] and
	// [store.Lifecycle]. Its Close also stops watcher.
	lifecycle struct {
		*state
		watcher *externalWatcher
	}
)

// writer holds the entity, relation and attachment writes WITHOUT the Tx
// serialization: a caller must hold txMu. [FSStore] takes it per write; the
// view of a Tx runs under the one the Tx holds. [softDeleter] and
// [schemaReload] are the other write paths.
type writer struct{ *state }

// opener fills a new [state] from disk, before the store is shared.
type opener struct{ *state }
