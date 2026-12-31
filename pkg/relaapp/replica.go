package relaapp

import (
	"context"
	"encoding/json"
	"errors"
)

// ReplicaRow is an owner-visible row of a single-user local document.
// To is empty for an entity. For a relation ID is the source, Type the
// relation name and To the target. Version is local to the reading store.
type ReplicaRow struct {
	ID         string                     `json:"id"`
	Type       string                     `json:"type"`
	To         string                     `json:"to,omitempty"`
	Version    string                     `json:"version,omitempty"`
	Properties map[string]json.RawMessage `json:"properties,omitempty"`
	Content    string                     `json:"content,omitempty"`
}

// ReplicaSnapshot covers the implicit-face graph, excluding side stores.
type ReplicaSnapshot struct {
	Shape string       `json:"shape"`
	Rows  []ReplicaRow `json:"rows"`
}

type localReplica interface {
	ReplicaRows(context.Context) (ReplicaSnapshot, error)
	ApplyReplicaRow(context.Context, string, ReplicaRow, bool) error
}

var errNoReplica = errors.New("replication requires an ordinary local document")

// ReplicaRows reads the local owner's graph. Never expose it to remote readers.
func (l *LocalProject) ReplicaRows(ctx context.Context) (ReplicaSnapshot, error) {
	done, err := l.enter()
	if err != nil {
		return ReplicaSnapshot{}, err
	}
	defer done()
	r, ok := l.p.(localReplica)
	if !ok || l.scratch != "" {
		return ReplicaSnapshot{}, errNoReplica
	}
	return r.ReplicaRows(ctx)
}

// ApplyReplicaRow creates a row with a stable ID when Version is empty.
// Replacement and non-cascading deletion require the local version observed
// by the caller. A remote version must never serve as this precondition.
func (l *LocalProject) ApplyReplicaRow(ctx context.Context, shape string, row ReplicaRow, remove bool) error {
	done, err := l.enter()
	if err != nil {
		return err
	}
	defer done()
	r, ok := l.p.(localReplica)
	if !ok || l.scratch != "" {
		return errNoReplica
	}
	return r.ApplyReplicaRow(ctx, shape, row, remove)
}
