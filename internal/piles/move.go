package piles

import (
	"context"
	"fmt"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// Move places Item immediately before Neighbor, or after it when After is set.
type Move struct {
	Item     entity.Ref
	Neighbor entity.Ref
	After    bool
}

// MoveItem changes one ordinary pile of the signed-in user. The store
// checks both items against the current pile under its write lock.
func (s *Service) MoveItem(ctx context.Context, id string, m Move) (err error) {
	defer func() { s.wakeActing(ctx, err) }()
	owner, err := s.writeOwner(ctx)
	if err != nil {
		return err
	}
	if !ValidID(id) {
		return ErrNotFound
	}
	if m.Item.IsZero() || m.Neighbor.IsZero() || m.Item == m.Neighbor {
		return fmt.Errorf("%w: choose two different items", ErrInvalid)
	}
	return s.store.MoveItem(ctx, owner, id, m)
}

// Place reorders items in place, keeping all metadata with each item.
func Place[T any](items []T, ref func(T) entity.Ref, m Move) error {
	from := slices.IndexFunc(items, func(it T) bool { return ref(it) == m.Item })
	to := slices.IndexFunc(items, func(it T) bool { return ref(it) == m.Neighbor })
	if from < 0 || to < 0 {
		return ErrNotFound
	}
	if from == to {
		return fmt.Errorf("%w: choose two different items", ErrInvalid)
	}
	if m.After {
		to++
	}
	if from < to {
		to--
	}
	item := items[from]
	if from < to {
		copy(items[from:to], items[from+1:to+1])
	} else {
		copy(items[to+1:from+1], items[to:from])
	}
	items[to] = item
	return nil
}
