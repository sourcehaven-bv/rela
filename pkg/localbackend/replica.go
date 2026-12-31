package localbackend

import (
	"context"
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
)

var errReplicaScope = errors.New("replication requires a matching, non-preview document without locked or faced rows")

func ownerContext(ctx context.Context) context.Context {
	return principal.With(ctx, principal.Principal{User: principal.SystemUser(), Tool: principal.ToolDesktop})
}

func (p *backend) ReplicaRows(ctx context.Context) (relaapp.ReplicaSnapshot, error) {
	var result relaapp.ReplicaSnapshot
	if p.preview {
		return result, errReplicaScope
	}
	ctx = ownerContext(ctx)
	result.Shape = metamodel.NewShapeProjection(p.svc.Meta()).Hash()
	err := p.svc.Store().Tx(ctx, func(tx store.Store) error {
		for e, err := range tx.ListEntities(ctx, store.EntityQuery{Faces: store.AllFaces()}) {
			if err != nil {
				return err
			}
			if !e.Face.IsImplicit() || e.IsLocked() || len(e.Redacted) > 0 {
				return errReplicaScope
			}
			result.Rows = append(result.Rows, relaapp.ReplicaRow{ID: e.ID, Type: e.Type, Version: string(store.VersionOf(e)), Properties: e.Properties, Content: e.Content})
		}
		for r, err := range tx.ListRelations(ctx, store.RelationQuery{}) {
			if err != nil {
				return err
			}
			if !r.FromFace.IsImplicit() || r.IsLocked() {
				return errReplicaScope
			}
			result.Rows = append(result.Rows, relaapp.ReplicaRow{ID: r.From, To: r.To, Type: r.Type, Version: string(store.RelationVersionOf(r)), Properties: r.Properties, Content: r.Content})
		}
		return nil
	})
	if err != nil {
		return relaapp.ReplicaSnapshot{}, err
	}
	return result, nil
}

func omittedKeys(old, next map[string]any) []string {
	var unset []string
	for k := range old {
		if _, ok := next[k]; !ok {
			unset = append(unset, k)
		}
	}
	return unset
}

func (p *backend) ApplyReplicaRow(ctx context.Context, shape string, row relaapp.ReplicaRow, remove bool) error {
	if p.preview || shape != metamodel.NewShapeProjection(p.svc.Meta()).Hash() || row.Type == "" || entity.ValidateID(row.ID) != nil {
		return errReplicaScope
	}
	if remove && row.Version == "" {
		return store.ErrConflict
	}
	ctx = ownerContext(ctx)
	if row.To != "" {
		return p.applyReplicaEdge(ctx, row, remove)
	}
	m := p.svc.EntityManager()
	if row.Version == "" {
		_, err := entitymanager.RecreateEntity(ctx, m, &entity.Entity{ID: row.ID, Type: row.Type, Content: row.Content, Properties: row.Properties})
		return err
	}
	ref := entity.Ref{ID: row.ID}
	current, err := p.svc.Store().GetEntity(ctx, ref)
	if err != nil {
		return err
	}
	if current.Type != row.Type || current.IsLocked() || string(store.VersionOf(current)) != row.Version {
		return store.ErrConflict
	}
	if remove {
		_, err = (entitymanager.IfMatchDeletes{M: m}).DeleteEntity(ctx, ref, false, store.EntityVersion(row.Version))
		return err
	}
	_, err = m.PatchEntity(ctx, row.ID, entity.Patch{Properties: row.Properties, Content: &row.Content, MetaUnset: omittedKeys(current.Properties, row.Properties), ExpectedVersion: row.Version})
	return err
}

func (p *backend) applyReplicaEdge(ctx context.Context, row relaapp.ReplicaRow, remove bool) error {
	if err := entity.ValidateID(row.To); err != nil {
		return err
	}
	m := p.svc.EntityManager()
	key := entity.RelationKey{From: row.ID, Type: row.Type, To: row.To}
	opts := entity.RelationOptions{Content: &row.Content, Properties: row.Properties, ExpectedVersion: row.Version}
	if row.Version == "" {
		_, err := m.CreateRelation(ctx, key, opts)
		return err
	}
	current, err := p.svc.Store().GetRelation(ctx, key)
	if err != nil {
		return err
	}
	if current.IsLocked() || string(store.RelationVersionOf(current)) != row.Version {
		return store.ErrConflict
	}
	if remove {
		return (entitymanager.IfMatchDeletes{M: m}).DeleteRelation(ctx, key, store.EntityVersion(row.Version))
	}
	opts.MetaUnset = omittedKeys(current.Properties, row.Properties)
	_, err = m.UpdateRelation(ctx, key, opts)
	return err
}
