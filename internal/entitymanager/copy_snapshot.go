package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

var ErrSnapshotConflict = errors.New("snapshot precondition failed")

type snapshotWriter interface {
	CaptureSnapshot(context.Context, store.SnapshotRequest) (int, error)
}

type snapshotSchema struct{ meta *metamodel.Metamodel }

func (s snapshotSchema) Projection() (hash string, data []byte) {
	p := metamodel.NewRenderProjection(s.meta)
	b, err := p.JSON()
	if err != nil {
		return "", nil
	}
	return p.Hash(), b
}

func (p *copyPlan) assignSnapshot(source, target *entity.Entity) error {
	snap := p.def.Snapshot
	if snap != nil && snap.Stage == metamodel.SnapshotVerify && snap.Projection != nil && p.expected != nil {
		if *p.expected <= 0 || fmt.Sprint(source.Properties[snap.Projection.Sequence]) != strconv.Itoa(*p.expected) {
			return ErrSnapshotConflict
		}
		return nil
	}
	if snap == nil || snap.Sequence == "" {
		if p.expected != nil {
			return ErrSnapshotConflict
		}
		return nil
	}
	prior := 0
	if p.existing != nil {
		n, err := strconv.Atoi(fmt.Sprint(p.existing.Properties[snap.Sequence]))
		if err != nil || n < 1 {
			return ErrSnapshotConflict
		}
		prior = n
	}
	if p.expected != nil && *p.expected != prior {
		return ErrSnapshotConflict
	}
	p.sequence = prior + 1
	if p.sequence <= 0 {
		return ErrSnapshotConflict
	}
	target.Properties[snap.Sequence] = p.sequence
	return nil
}

func (p *copyPlan) checkSnapshot(ctx context.Context, view store.Store) error {
	if p.def.Snapshot == nil {
		return nil
	}
	if _, ok := view.(snapshotWriter); !ok {
		return errors.New("snapshot requires a transaction with history")
	}
	if p.created {
		if _, err := view.GetEntity(ctx, p.entity.Ref()); !errors.Is(err, store.ErrNotFound) {
			if err != nil {
				return err
			}
			return ErrSnapshotConflict
		}
	}
	if p.projection != nil {
		if err := p.projection.check(ctx, view); err != nil {
			return err
		}
	}
	src, err := view.GetEntity(ctx, p.source.Ref())
	if err != nil {
		return err
	}
	if store.VersionOf(src) != store.VersionOf(p.source) {
		return ErrSnapshotConflict
	}
	if p.sequence > 0 && fmt.Sprint(p.entity.Properties[p.def.Snapshot.Sequence]) != strconv.Itoa(p.sequence) {
		return ErrSnapshotConflict
	}
	return nil
}

func (p *copyPlan) capture(ctx context.Context, view store.Store, meta *metamodel.Metamodel, r *CopyResult) error {
	if p.def.Snapshot == nil {
		return nil
	}
	w, ok := view.(snapshotWriter)
	if !ok {
		return errors.New("snapshot requires transactional history")
	}
	version, err := w.CaptureSnapshot(ctx, store.SnapshotRequest{
		Target: p.entity.Ref(), Projection: snapshotSchema{meta},
	})
	if errors.Is(err, store.ErrConflict) {
		return ErrSnapshotConflict
	}
	if err != nil {
		return err
	}
	r.Version = version
	r.Sequence = p.sequence
	return nil
}
