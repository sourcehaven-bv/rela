//go:build (!postgres && !memorybackend) || sqlite

package appbuild

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/search/bleveindex"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// staleMarkerFile names the file, next to the on-disk index directory,
// that a process touches when it writes without holding the index lock.
const staleMarkerFile = "search.stale"

// staleMarkerMode is the stale marker's permission: owner read and write.
const staleMarkerMode = 0o600

// writeTracker forwards store events to an optional index and records
// what the owner needs at close: whether any forward failed and when the
// last write landed. onWrite runs after each event; fallback processes
// use it to touch the stale marker (BUG-P5QXDSU).
type writeTracker struct {
	next      store.FaceObserver
	onWrite   func()
	failed    atomic.Bool
	lastWrite atomic.Int64
}

// newWriteTracker forwards to opened.idx when there is one. A process that
// writes without the index lock touches the stale marker after each write.
func newWriteTracker(opened openedIndex) *writeTracker {
	w := &writeTracker{}
	if opened.idx != nil {
		w.next = opened.idx
	}
	if !opened.persistent && opened.marker != "" {
		marker := opened.marker
		touchStaleMarker(marker)
		w.onWrite = func() { touchStaleMarker(marker) }
	}
	return w
}

func (w *writeTracker) record(err error) error {
	if err != nil {
		w.failed.Store(true)
	}
	w.lastWrite.Store(time.Now().UnixNano())
	if w.onWrite != nil {
		w.onWrite()
	}
	return err
}

func (w *writeTracker) forward(fn func(store.FaceObserver) error) error {
	if w.next == nil {
		return w.record(nil)
	}
	return w.record(fn(w.next))
}

func (w *writeTracker) EntityPut(e *entity.Entity) error {
	return w.forward(func(o store.FaceObserver) error { return o.EntityPut(e) })
}

func (w *writeTracker) EntityDelete(id string) error {
	return w.forward(func(o store.FaceObserver) error { return o.EntityDelete(id) })
}

func (w *writeTracker) EntityRenamed(oldID string, renamed *entity.Entity) error {
	return w.forward(func(o store.FaceObserver) error { return o.EntityRenamed(oldID, renamed) })
}

func (w *writeTracker) EntityFaceDelete(id string, p entity.Face) error {
	return w.forward(func(o store.FaceObserver) error { return o.EntityFaceDelete(id, p) })
}

// relationWriteBuffer sizes the relation event subscription. A dropped
// event only leaves the watermark where it was.
const relationWriteBuffer = 256

// watchRelations records relation writes, which reach the store's event
// feed but not its entity observers. The returned stop drains what is
// still queued, so a write just before Close counts.
func (w *writeTracker) watchRelations(feed store.Watcher) (stop func()) {
	events, cancel := feed.Subscribe(relationWriteBuffer)
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		for {
			select {
			case <-done:
				return
			case ev, ok := <-events:
				if !ok {
					return
				}
				w.recordRelation(ev)
			}
		}
	}()
	return func() {
		close(done)
		<-exited
		for {
			select {
			case ev, ok := <-events:
				if !ok {
					cancel()
					return
				}
				w.recordRelation(ev)
			default:
				cancel()
				return
			}
		}
	}
}

func (w *writeTracker) recordRelation(ev store.Event) {
	switch ev.Op {
	case store.EventRelationCreated, store.EventRelationUpdated, store.EventRelationDeleted:
		_ = w.record(nil)
	default:
	}
}

// touchStaleMarker sets the marker's mtime to now, creating it if needed.
// The time is always set explicitly: a new file takes its mtime from the
// kernel's coarse clock, which can read earlier than time.Now.
func touchStaleMarker(path string) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(path, nil, staleMarkerMode); err != nil {
			slog.Warn("appbuild: could not mark search index stale", "path", path, "error", err)
			return
		}
	}
	now := time.Now()
	if err := os.Chtimes(path, now, now); err != nil {
		slog.Warn("appbuild: could not mark search index stale", "path", path, "error", err)
	}
}

// staleMarkerAfter reports whether the marker exists with an mtime at or
// after t. A marker that cannot be read counts as after t, failing closed.
func staleMarkerAfter(path string, t time.Time) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		return true
	}
	return !info.ModTime().Before(t)
}

// persistentIndex closes an on-disk index held under its lock. When the
// index was current at open and every write since reached it, Close moves
// the watermark to the store's mtime, so the next process skips the
// backfill. It does not when the store changed after this process's last
// write, or when a process without the lock wrote since open.
type persistentIndex struct {
	*bleveindex.Index
	st       store.Store
	tracker  *writeTracker
	marker   string
	openedAt time.Time
	trusted  bool
	stopRels func()
}

func (p *persistentIndex) Close() error {
	if p.stopRels != nil {
		p.stopRels()
	}
	p.advanceWatermark(context.Background())
	return p.Index.Close()
}

func (p *persistentIndex) advanceWatermark(ctx context.Context) {
	last := p.tracker.lastWrite.Load()
	if !p.trusted || last == 0 || p.tracker.failed.Load() {
		return
	}
	stored, err := p.st.LastModified(ctx)
	if err != nil || stored.IsZero() || stored.After(time.Unix(0, last)) {
		return
	}
	if staleMarkerAfter(p.marker, p.openedAt) {
		return
	}
	markIndexBackfilled(p.Index, stored)
}
