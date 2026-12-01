//go:build !postgres && !memorybackend

package appbuild

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/search/bleveindex"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

type failingObserver struct{ store.FaceObserver }

func (failingObserver) EntityPut(*entity.Entity) error { return errors.New("index down") }

// A clean close after an in-process write moves the watermark, so the next
// process finds the index current instead of rebuilding it (BUG-P5QXDSU).
// Each other case is a reason the index may not cover the store.
func TestPersistentIndex_AdvancesWatermarkOnlyWhenCovered(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		trusted      bool
		write        bool
		failForward  bool
		storeAfter   bool
		markerTouch  bool
		wantAdvanced bool
	}{
		{name: "own write, nothing else", trusted: true, write: true, wantAdvanced: true},
		{name: "no write", trusted: true},
		{name: "index was not current at open", write: true},
		{name: "index write failed", trusted: true, write: true, failForward: true},
		{name: "store changed after own write", trusted: true, write: true, storeAfter: true},
		{name: "unlocked process wrote", trusted: true, write: true, markerTouch: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			idx, err := bleveindex.NewMem()
			if err != nil {
				t.Fatalf("new index: %v", err)
			}
			t.Cleanup(func() { _ = idx.Close() })
			marker := filepath.Join(t.TempDir(), staleMarkerFile)
			openedAt := time.Now()

			tracker := newWriteTracker(openedIndex{idx: idx, marker: marker, persistent: true})
			if tc.failForward {
				tracker.next = failingObserver{FaceObserver: idx}
			}
			if tc.write {
				_ = tracker.EntityPut(&entity.Entity{ID: "TKT-1", Type: "ticket"})
			}
			mtime := time.Unix(0, tracker.lastWrite.Load())
			if !tc.write {
				mtime = time.Now()
			}
			if tc.storeAfter {
				mtime = mtime.Add(time.Second)
			}
			if tc.markerTouch {
				touchStaleMarker(marker)
			}

			p := &persistentIndex{
				Index: idx, tracker: tracker, marker: marker, openedAt: openedAt, trusted: tc.trusted,
				st: &fixedMtimeStore{Store: memstore.New(), mtime: mtime},
			}
			p.advanceWatermark(context.Background())

			got, err := idx.Watermark(backfillWatermarkKey)
			if err != nil {
				t.Fatalf("watermark: %v", err)
			}
			if advanced := !got.IsZero(); advanced != tc.wantAdvanced {
				t.Errorf("watermark advanced = %v, want %v", advanced, tc.wantAdvanced)
			}
		})
	}
}

// A stale marker touched at or after the watermark means a process wrote
// without the index lock, so the index is not current.
func TestIndexIsCurrent_StaleMarker(t *testing.T) {
	t.Parallel()

	idx, err := bleveindex.NewMem()
	if err != nil {
		t.Fatalf("new index: %v", err)
	}
	t.Cleanup(func() { _ = idx.Close() })
	backing := memstore.New()
	seedEntities(t, backing, 2)
	if err := backfillBleveInto(context.Background(), idx, backing); err != nil {
		t.Fatalf("seed index: %v", err)
	}
	watermark := time.Now()
	if err := idx.SetWatermark(backfillWatermarkKey, watermark); err != nil {
		t.Fatalf("set watermark: %v", err)
	}
	st := &fixedMtimeStore{Store: backing, mtime: watermark.Add(-time.Minute)}
	marker := filepath.Join(t.TempDir(), staleMarkerFile)

	if !indexIsCurrent(context.Background(), idx, st, marker) {
		t.Fatal("no marker: want current")
	}
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := watermark.Add(-time.Minute)
	if err := os.Chtimes(marker, old, old); err != nil {
		t.Fatal(err)
	}
	if !indexIsCurrent(context.Background(), idx, st, marker) {
		t.Error("marker older than watermark: want current")
	}
	touchStaleMarker(marker)
	if indexIsCurrent(context.Background(), idx, st, marker) {
		t.Error("marker touched after watermark: want not current")
	}
}

// A process without the index lock touches the marker at open and after
// each write.
func TestWriteTracker_FallbackTouchesMarker(t *testing.T) {
	t.Parallel()

	marker := filepath.Join(t.TempDir(), staleMarkerFile)
	tracker := newWriteTracker(openedIndex{marker: marker})
	info, err := os.Stat(marker)
	if err != nil {
		t.Fatalf("marker not created at open: %v", err)
	}
	old := info.ModTime().Add(-time.Hour)
	if err := os.Chtimes(marker, old, old); err != nil {
		t.Fatal(err)
	}
	if err := tracker.EntityDelete("TKT-1"); err != nil {
		t.Fatalf("EntityDelete: %v", err)
	}
	if !staleMarkerAfter(marker, old.Add(time.Minute)) {
		t.Error("marker not touched after write")
	}
}

// A relation write reaches the store's event feed, not its entity
// observers. Stopping the watch counts one that is still queued.
func TestWriteTracker_RelationWriteCounts(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	st := memstore.New()
	seedEntities(t, st, 2)
	tracker := newWriteTracker(openedIndex{})
	stop := tracker.watchRelations(st)
	if _, err := st.CreateRelation(ctx, entity.RelationKey{From: "TKT-00000", Type: "depends-on", To: "TKT-00001"}, nil); err != nil {
		t.Fatalf("create relation: %v", err)
	}
	stop()
	if tracker.lastWrite.Load() == 0 {
		t.Error("relation write not recorded")
	}
}
