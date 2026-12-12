package cli

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/cmdexec"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/natsort"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/transform"
)

// RenderCmd renders one entity to a file via a registered transform (e.g. pdf,
// docx). The transforms come from the metamodel `transforms:` registry; this
// command wires the built-in entity renderer to the transform engine. Unlike
// `export` (a JSON/CSV/YAML data dump), `render` produces a presentation
// document converted by an external tool.
type RenderCmd struct {
	ID string `arg:"" help:"Entity address to render: ID, or ID@face for a type with faces."`
	// No short flags: -o is the global --output and kong rejects the collision.
	Transform string `required:"" help:"Registered transform name (e.g. pdf, docx)."`
	Out       string `required:"" help:"Output file path."`
}

// Run dispatches `rela render <id> --transform <name> --out <file>`.
func (c *RenderCmd) Run(ctx context.Context, svc *readServices) error {
	reg := transform.RegistryFromMetamodel(svc.Meta)
	if _, ok := reg[c.Transform]; !ok {
		return fmt.Errorf("unknown transform %q (configured transforms: %s)",
			c.Transform, transformNames(reg))
	}

	e, err := readAddress(ctx, svc.Store, svc.Families, svc.World, c.ID)
	if err != nil {
		return fmt.Errorf("entity %q: %w", c.ID, err)
	}

	renderer := transform.EntityRenderer{
		Entity:    e,
		Meta:      svc.Meta,
		Relations: c.relationGroups(ctx, svc, e.ID),
	}

	if exposedErr := cmdexec.CheckProjectNotExposed(svc.Paths.Root); exposedErr != nil {
		return exposedErr
	}
	res, err := transform.NewEngine().Run(ctx, svc.Paths.Root, reg, c.Transform, renderer)
	if err != nil {
		return fmt.Errorf("render %q as %q: %w", c.ID, c.Transform, err)
	}

	if werr := os.WriteFile(c.Out, res.Data, 0o644); werr != nil {
		return fmt.Errorf("write %q: %w", c.Out, werr)
	}
	if !quiet {
		fmt.Printf("Wrote %s (%s, %d bytes)\n", c.Out, res.Produces, len(res.Data))
	}
	return nil
}

// relationGroups resolves the entity's outgoing relations into display groups
// (relation label + neighbor display titles) for the entity renderer. The CLI
// runs as the operator (no ACL scoping), so it shows all neighbors. A
// neighbor's title comes from the face the CLI's world selects, loaded for
// every neighbor in one query; a neighbor the world resolves to no face shows
// its id.
func (c *RenderCmd) relationGroups(ctx context.Context, svc *readServices, id string) []transform.RelationGroup {
	var rels []*entity.Relation
	q := store.RelationQuery{EntityID: id, Direction: store.DirectionOutgoing}
	for rel, err := range svc.Store.ListRelations(ctx, q) {
		if err != nil {
			break
		}
		rels = append(rels, rel)
	}
	ids := make([]string, 0, len(rels))
	for _, rel := range rels {
		ids = append(ids, rel.To)
	}
	rows := rowsInWorld(ctx, svc.Store, svc.World, ids)

	byType := map[string][]string{}
	for _, rel := range rels {
		title := rel.To
		if node, ok := rows[rel.To]; ok {
			title = transform.DisplayTitle(svc.Meta, node)
		}
		byType[rel.Type] = append(byType[rel.Type], title)
	}

	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	slices.Sort(types)

	groups := make([]transform.RelationGroup, 0, len(types))
	for _, t := range types {
		label := t
		if def, ok := svc.Meta.GetRelationDef(t); ok && def.Label != "" {
			label = def.Label
		}
		neighbors := byType[t]
		natsort.Strings(neighbors)
		groups = append(groups, transform.RelationGroup{Label: label, Neighbors: neighbors})
	}
	return groups
}

func transformNames(reg transform.Registry) string {
	names := make([]string, 0, len(reg))
	for _, nd := range reg.FromMarkdown() {
		names = append(names, nd.Name)
	}
	if len(names) == 0 {
		return "(none configured)"
	}
	return strings.Join(names, ", ")
}
