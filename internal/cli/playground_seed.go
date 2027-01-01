package cli

import (
	"context"
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/projectsetup"
)

func createPlayground(ctx context.Context, name string) (playgroundResult, error) {
	var result playgroundResult
	if !supportsPlayground() {
		return result, errors.New("playground needs the filesystem or SQLite build of rela")
	}
	dir, err := projectsetup.Playground(name, func(root string, sample projectsetup.StarterExample) error {
		ids, err := populatePlayground(ctx, root, sample)
		result.Records = ids
		return err
	})
	result.Root = dir
	return result, err
}

func populatePlayground(
	ctx context.Context, root string, sample projectsetup.StarterExample,
) (ids []string, err error) {
	svc, log, err := openPlayground(ctx, root)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, log.Close()) }()
	defer func() { err = errors.Join(err, svc.Close()) }()
	bind, err := appbuild.IdentityBinder(svc)
	if err != nil {
		return nil, err
	}
	bound, err := bind(ctx)
	if err != nil {
		return nil, err
	}
	return createStarterRecords(bound, svc.EntityManager(), sample)
}

func createStarterRecords(
	ctx context.Context, manager *entitymanager.Manager, sample projectsetup.StarterExample,
) ([]string, error) {
	row := entity.New("", sample.Kind)
	row.SetString("title", sample.Title)
	if sample.Property != "" {
		row.SetString(sample.Property, sample.Value)
	}
	made, err := manager.CreateEntity(ctx, row, entity.CreateOptions{})
	if err != nil {
		return nil, err
	}

	if sample.Other == "" {
		return []string{made.Entity.ID}, nil
	}
	other := entity.New("", sample.Other)
	other.SetString("name", sample.Name)
	parent, err := manager.CreateEntity(ctx, other, entity.CreateOptions{})
	if err != nil {
		return nil, err
	}
	key := entity.RelationKey{
		From: made.Entity.ID, FromFace: made.Entity.Face, Type: sample.Relation, To: parent.Entity.ID,
	}
	if _, err = manager.CreateRelation(ctx, key, entity.RelationOptions{}); err != nil {
		return nil, err
	}
	return []string{made.Entity.ID, parent.Entity.ID}, nil
}
