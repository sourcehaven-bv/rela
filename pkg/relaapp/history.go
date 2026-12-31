package relaapp

import (
	"context"
	"errors"
)

// LocalHistory is the optional version-tag capability of a single-user
// backend. It is scoped to the default face, just like local connectors.
type LocalHistory interface {
	VersionByTag(ctx context.Context, id, tag string) (map[string]string, error)
	TagCurrent(ctx context.Context, id, tag string, expected map[string]string) error
}

var errNoHistory = errors.New("local project does not support version tags")

// VersionByTag returns only string properties of the tagged version.
// A missing tag returns nil, distinct from a version with no strings.
func (l *LocalProject) VersionByTag(ctx context.Context, id, tag string) (map[string]string, error) {
	done, err := l.enter()
	if err != nil {
		return nil, err
	}
	defer done()
	h, ok := l.p.(LocalHistory)
	if !ok || l.scratch != "" {
		return nil, errNoHistory
	}
	return h.VersionByTag(ctx, id, tag)
}

// TagCurrent pins the current version if its string properties match expected.
// An absent optional string compares equal to an empty string.
func (l *LocalProject) TagCurrent(ctx context.Context, id, tag string, expected map[string]string) error {
	done, err := l.enter()
	if err != nil {
		return err
	}
	defer done()
	h, ok := l.p.(LocalHistory)
	if !ok || l.scratch != "" {
		return errNoHistory
	}
	return h.TagCurrent(ctx, id, tag, expected)
}
