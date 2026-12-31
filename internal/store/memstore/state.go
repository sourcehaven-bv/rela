package memstore

import (
	"sync"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// state is the data of a [MemStore] and the lock that guards it. The read
// views, [writer] and [softDeleter] share one state by pointer and take mu
// themselves; none has a lock of its own. Methods on state are called with
// mu held.
type state struct {
	mu            sync.RWMutex
	entities      map[string]*entity.Entity   // ID -> entity
	entityOrder   []string                    // sorted entity IDs
	relations     map[string]*entity.Relation // key -> relation
	relationOrder []string                    // sorted relation keys
	attachments   map[string]*attachment      // "entityID/property/fileName" -> data
	subscribers   map[int]chan store.Event
	nextSubID     int
	observers     []store.EntityObserver // notified synchronously on entity writes

	// marked holds the families taken out of the live maps by a soft
	// delete, keyed by bare id (see softdelete.go).
	marked map[string]*markedFamily

	// clock stamps UpdatedAt and soft deletes; see [WithClock].
	//
	// Nil: never — New defaults it to the wall clock.
	clock func() time.Time
}

// reads holds the reads, which never take txMu. [MemStore] and the view of
// a Tx both embed it.
type reads struct {
	graphReads
	attachmentReads
	lifecycle
}

func newReads(st *state) reads {
	return reads{
		graphReads:      graphReads{entityReads{st}, relationReads{st}},
		attachmentReads: attachmentReads{st},
		lifecycle:       lifecycle{st},
	}
}

type (
	// entityReads implements [store.EntityReader] and the optional header
	// and mention reads.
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
	// [store.Lifecycle].
	lifecycle struct{ *state }
)

// writer holds the entity, relation and attachment writes WITHOUT the Tx
// serialization: a caller must hold txMu. [MemStore] takes it per write;
// the view of a Tx runs under the one the Tx holds. Soft deletes are the
// other write path; see [softDeleter].
type writer struct{ *state }
