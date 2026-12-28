// Package replica reconciles complete snapshots of a fixed set of string
// fields for a single-user replica. Persist enough state with the row to
// reconstruct the merge base, for example from tagged version history.
// A provider owns identity, ordering and conditional writes. Never feed this
// API partial or ACL-redacted rows. Use a field for archival, not hard deletes.
package replica

import (
	"errors"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/syncmerge"
)

// Fields is a complete snapshot, including empty strings for cleared values.
type Fields map[string]string

// State holds the last observed snapshot and its non-secret provider revision.
// Revision is a concurrency marker, never an access credential.
// Conflicts block upload until a human has chosen the values to retain.
type State struct {
	Base      Fields   `json:"base,omitempty"`
	Revision  string   `json:"token,omitempty"`
	Conflicts []string `json:"conflicts,omitempty"`
}

// Pending reports whether a provider should upload the current snapshot.
func (s State) Pending(local Fields) bool {
	return len(s.Conflicts) == 0 && !maps.Equal(local, s.Base)
}

func (s State) matchesSchema(fields Fields) bool {
	if len(fields) == 0 || len(fields) != len(s.Base) {
		return false
	}
	for key := range s.Base {
		if _, ok := fields[key]; !ok {
			return false
		}
	}
	return true
}

// Acknowledge records exactly what was sent. The current row may have
// changed while the upload was in flight. Never advance past a newer fetch.
func (s State) Acknowledge(previous string, sent Fields, token string) (State, error) {
	if previous != s.Revision || token == "" || len(sent) == 0 || len(s.Conflicts) > 0 {
		return s, errors.New("invalid or stale replica acknowledgement")
	}
	if s.Base != nil && !s.matchesSchema(sent) {
		return s, errors.New("replica schema mismatch")
	}
	return State{Base: maps.Clone(sent), Revision: token}, nil
}

func snapshot(f Fields) map[string]any {
	m := make(map[string]any, len(f))
	for k, v := range f {
		m[k] = v
	}
	return m
}

// Receive merges a provider snapshot. Nil local denotes first download.
// A repeated fetch cannot silently clear an unresolved conflict.
func (s State) Receive(local, remote Fields, token string) (Fields, State, error) {
	if len(remote) == 0 || token == "" {
		return nil, s, errors.New("missing replica data")
	}
	next := State{Base: maps.Clone(remote), Revision: token}
	if local == nil && s.Base == nil {
		return maps.Clone(remote), next, nil
	}
	if len(remote) != len(local) || (s.Base != nil && len(remote) != len(s.Base)) {
		return nil, s, errors.New("replica schema mismatch")
	}
	var fields []syncmerge.Field
	for name := range remote {
		_, ok := local[name]
		_, known := s.Base[name]
		if !ok || (s.Base != nil && !known) {
			return nil, s, errors.New("unknown replica field")
		}
		fields = append(fields, syncmerge.Field{Name: name, Kind: syncmerge.KindString})
	}
	var base *syncmerge.State
	if s.Base != nil {
		base = &syncmerge.State{Properties: snapshot(s.Base)}
	}
	result, err := syncmerge.Merge(fields, base,
		syncmerge.State{Properties: snapshot(local)},
		syncmerge.Theirs{Properties: snapshot(remote)})
	if err != nil {
		return nil, s, err
	}
	merged := maps.Clone(local)
	for key := range result.Write {
		merged[key] = remote[key]
	}
	for _, c := range result.Conflicts {
		next.Conflicts = append(next.Conflicts, c.Field)
	}
	for _, key := range s.Conflicts {
		if local[key] != remote[key] {
			merged[key] = local[key]
			next.Conflicts = append(next.Conflicts, key)
		}
	}
	slices.Sort(next.Conflicts)
	next.Conflicts = slices.Compact(next.Conflicts)
	return merged, next, nil
}

// Resolve accepts the remote value for the selected conflicts and keeps
// the local value for the others. Pass the token displayed to the user.
func (s State) Resolve(local Fields, token string, useRemote []string) (Fields, State, error) {
	if token != s.Revision || len(s.Conflicts) == 0 {
		return nil, s, errors.New("conflict changed")
	}
	if !s.matchesSchema(local) {
		return nil, s, errors.New("replica schema mismatch")
	}
	out := maps.Clone(local)
	for _, key := range useRemote {
		if !slices.Contains(s.Conflicts, key) {
			return nil, s, errors.New("not a conflicting field")
		}
		out[key] = s.Base[key]
	}
	s.Conflicts = nil
	return out, s, nil
}
