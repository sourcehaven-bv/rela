package localbackend

import (
	"context"
	"encoding/json"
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
		txCtx := store.ContextInTx(ctx)
		q := store.EntityQuery{Faces: store.AllFaces(), Limit: 256}
		for {
			page, err := tx.ListEntitiesPage(txCtx, q)
			if err != nil {
				return err
			}
			for _, e := range page.Items {
				if !e.Face.IsImplicit() || e.IsLocked() || len(e.Redacted) > 0 {
					return errReplicaScope
				}
				props, err := encodedFields(e.Properties)
				if err != nil {
					return err
				}
				result.Rows = append(result.Rows, relaapp.ReplicaRow{
					ID: e.ID, Type: e.Type, Version: string(store.VersionOf(e)), Properties: props, Content: e.Content,
				})
			}
			if page.NextCursor == "" {
				break
			}
			q.Cursor = page.NextCursor
		}
		return readEdges(txCtx, tx, &result)
	})
	if err != nil {
		return relaapp.ReplicaSnapshot{}, err
	}
	return result, nil
}

func encodedFields(props map[string]any) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(props))
	for k, v := range props {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		out[k] = b
	}
	return out, nil
}

func readEdges(ctx context.Context, tx store.Store, result *relaapp.ReplicaSnapshot) error {
	q := store.RelationQuery{Limit: 256}
	for {
		page, err := tx.ListRelationsPage(ctx, q)
		if err != nil {
			return err
		}
		for _, r := range page.Items {
			if !r.FromFace.IsImplicit() || r.IsLocked() {
				return errReplicaScope
			}
			props, err := encodedFields(r.Properties)
			if err != nil {
				return err
			}
			result.Rows = append(result.Rows, relaapp.ReplicaRow{
				ID: r.From, To: r.To, Type: r.Type, Version: string(store.RelationVersionOf(r)),
				Properties: props, Content: r.Content,
			})
		}
		if page.NextCursor == "" {
			return nil
		}
		q.Cursor = page.NextCursor
	}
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
	if p.preview || shape != metamodel.NewShapeProjection(p.svc.Meta()).Hash() ||
		row.Type == "" || entity.ValidateID(row.ID) != nil {

		return errReplicaScope
	}
	if remove && row.Version == "" {
		return store.ErrConflict
	}
	props := map[string]any{}
	for k, v := range row.Properties {
		var value any
		if err := json.Unmarshal(v, &value); err != nil {
			return err
		}
		props[k] = value
	}
	ctx = ownerContext(ctx)
	if row.To != "" {
		return p.applyReplicaEdge(ctx, row, props, remove)
	}
	m := p.svc.EntityManager()
	if row.Version == "" {
		_, err := entitymanager.RecreateEntity(ctx, m, &entity.Entity{
			ID: row.ID, Type: row.Type, Content: row.Content, Properties: props,
		})
		return err
	}
	ref := entity.Ref{ID: row.ID, Face: entity.ImplicitFace}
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
	_, err = m.PatchEntity(ctx, row.ID, entity.Patch{
		Properties: props, Content: &row.Content,
		MetaUnset: omittedKeys(current.Properties, props), ExpectedVersion: row.Version,
	})
	return err
}

func (p *backend) applyReplicaEdge(
	ctx context.Context, row relaapp.ReplicaRow, props map[string]any, remove bool,
) error {
	if err := entity.ValidateID(row.To); err != nil {
		return err
	}
	m := p.svc.EntityManager()
	key := entity.RelationKey{From: row.ID, FromFace: entity.ImplicitFace, Type: row.Type, To: row.To}
	opts := entity.RelationOptions{Content: &row.Content, Properties: props, ExpectedVersion: row.Version}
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
	opts.MetaUnset = omittedKeys(current.Properties, props)
	_, err = m.UpdateRelation(ctx, key, opts)
	return err
}
