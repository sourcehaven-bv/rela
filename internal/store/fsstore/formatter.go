package fsstore

import (
	"context"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// FSStore satisfies store.Formatter directly.
var _ store.Formatter = (*FSStore)(nil)

// FormatEntity reads the persisted file of the face ref addresses, formats
// the canonical version, and compares. If they differ and !dryRun, it
// rewrites the file.
func (s *FSStore) FormatEntity(ctx context.Context, ref entity.Ref, dryRun bool) (bool, error) {
	e, err := s.GetEntity(ctx, ref)
	if err != nil {
		return false, fmt.Errorf("get entity: %w", err)
	}

	s.writes.mu.RLock()
	order := s.writes.layout.propertyOrder(e.Type)
	key := s.writes.layout.entityFileKey(e.Type, stateKey(e.ID, e.Face))
	s.writes.mu.RUnlock()

	formatted, err := formatEntity(e, order)
	if err != nil {
		return false, fmt.Errorf("format entity: %w", err)
	}

	currentBytes, err := s.writes.rooted.ReadFile(key)
	if err != nil {
		return false, fmt.Errorf("read entity file: %w", err)
	}

	if string(currentBytes) == formatted {
		return false, nil
	}

	if dryRun {
		return true, nil
	}

	if err := s.UpdateEntity(ctx, e); err != nil {
		return false, err
	}
	return true, nil
}

// FormatRelation reads the persisted relation file, formats the canonical version,
// and compares. If they differ and !dryRun, it rewrites the file.
func (s *FSStore) FormatRelation(ctx context.Context, k entity.RelationKey, dryRun bool) (bool, error) {
	r, err := s.GetRelation(ctx, k)
	if err != nil {
		return false, fmt.Errorf("get relation: %w", err)
	}

	s.writes.mu.RLock()
	key := s.writes.layout.relationFileKeyMeta(relationMeta{From: k.From, Type: k.Type, To: k.To, FromFace: k.FromFace})
	s.writes.mu.RUnlock()

	formatted, err := formatRelation(r)
	if err != nil {
		return false, fmt.Errorf("format relation: %w", err)
	}

	currentBytes, err := s.writes.rooted.ReadFile(key)
	if err != nil {
		return false, fmt.Errorf("read relation file: %w", err)
	}

	if string(currentBytes) == formatted {
		return false, nil
	}

	if dryRun {
		return true, nil
	}

	data := store.RelationData{Content: r.Content, Properties: r.Properties}
	if _, err := s.UpdateRelation(ctx, k, data); err != nil {
		return false, err
	}
	return true, nil
}
