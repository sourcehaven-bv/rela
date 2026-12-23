package sqlitestore

import (
	"sync"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// hub delivers committed writes: events to subscribers, and entity callbacks
// to observers. The root store and every transaction view share one hub, so a
// write made inside a Tx reaches subscribers registered outside it.
//
// It delivers at once. Holding a note back until the commit is the job of
// [session.afterCommit].
type hub struct {
	// observers receive derived-state callbacks. Fixed at construction; see
	// WithObserver.
	observers []store.EntityObserver

	mu   sync.Mutex
	subs map[int]chan store.Event
	next int
}

func newHub() *hub { return &hub{subs: map[int]chan store.Event{}} }

// Subscribe implements store.Watcher. Events are sent without holding any
// write lock and dropped when a subscriber's buffer is full, per that
// contract.
func (s *Store) Subscribe(bufSize int) (events <-chan store.Event, cancel func()) {
	return s.hub.subscribe(bufSize)
}

func (h *hub) subscribe(bufSize int) (events <-chan store.Event, cancel func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	id := h.next
	h.next++
	ch := make(chan store.Event, bufSize)
	h.subs[id] = ch

	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if c, ok := h.subs[id]; ok {
			delete(h.subs, id)
			close(c)
		}
	}
}

// closeSubscribers closes and forgets every subscriber channel.
func (h *hub) closeSubscribers() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, ch := range h.subs {
		delete(h.subs, id)
		close(ch)
	}
}

// publish does the non-blocking fan-out. A full buffer drops the event. It
// sends outside the lock, so a slow subscriber cannot stall a writer.
func (h *hub) publish(ev store.Event) {
	h.mu.Lock()
	chans := make([]chan store.Event, 0, len(h.subs))
	for _, ch := range h.subs {
		chans = append(chans, ch)
	}
	h.mu.Unlock()

	for _, ch := range chans {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (h *hub) entityPut(e *entity.Entity) {
	for _, o := range h.observers {
		_ = o.EntityPut(e)
	}
}

func (h *hub) faceDeleted(id string, p entity.Face) {
	for _, o := range h.observers {
		if fo, ok := o.(store.FaceObserver); ok {
			_ = fo.EntityFaceDelete(id, p)
		}
	}
}

func (h *hub) lastFaceDeleted(id string) {
	for _, o := range h.observers {
		if _, ok := o.(store.FaceObserver); ok {
			continue
		}
		_ = o.EntityDelete(id)
	}
}

func (h *hub) entityRenamed(oldID string, renamed *entity.Entity) {
	for _, o := range h.observers {
		_ = o.EntityRenamed(oldID, renamed)
	}
}
