package localbackend

import (
	"context"
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
)

var _ relaapp.LocalHistory = (*backend)(nil)

func (p *backend) VersionByTag(ctx context.Context, id, tag string) (map[string]any, error) {
	reader := appbuild.VersionTagReader(p.svc)
	if p.preview || reader == nil {
		return nil, store.ErrHistoryUnsupported
	}
	name, err := store.ParseVersionTagName(tag)
	if err != nil {
		return nil, err
	}
	v, err := reader.VersionByTag(ctx, entity.Ref{ID: id}, name)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil //nolint:nilnil // Missing tag is the documented first-sync result.
	}
	if err != nil {
		return nil, err
	}
	return v.Properties, nil
}

func (p *backend) TagCurrent(ctx context.Context, id, tag string, expected map[string]string) error {
	if p.preview {
		return store.ErrHistoryUnsupported
	}
	name, err := store.ParseVersionTagName(tag)
	if err != nil {
		return err
	}
	ctx = principal.With(ctx, principal.Principal{User: principal.SystemUser(), Tool: principal.ToolDesktop})
	ref := entity.Ref{ID: id}
	read := p.svc.Store().GetEntity
	row, err := read(ctx, ref)
	if err != nil {
		return err
	}
	for k, want := range expected {
		value, ok := row.Properties[k]
		if (!ok && want != "") || (ok && value != want) {
			return store.ErrConflict
		}
	}
	_, err = appbuild.VersionTags(p.svc).TagCurrent(ctx, ref, name, store.VersionOf(row), read)
	return err
}
