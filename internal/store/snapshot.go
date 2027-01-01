package store

import "github.com/Sourcehaven-BV/rela/internal/entity"

// SnapshotRequest binds a target face to the schema used for its history.
type SnapshotRequest struct {
	Target     entity.Ref
	Projection ProjectionProvider
}
