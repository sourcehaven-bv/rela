package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/Sourcehaven-BV/rela/internal/cmdexec"
	"github.com/Sourcehaven-BV/rela/internal/datamigration"
	"github.com/Sourcehaven-BV/rela/internal/git"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// MigrateDiffCmd compares the schema shape at a git ref with the working
// tree and can draft the migration the change needs.
type MigrateDiffCmd struct {
	Ref         string `help:"Git revision whose schema.yaml is the old side." default:"HEAD"`
	Write       bool   `help:"Write a migration draft to migrations/ when the change needs one." xor:"draft"`
	Stdout      bool   `help:"Print the migration draft instead of writing it." xor:"draft"`
	Description string `help:"One-line description embedded in the draft." default:""`
}

type diffDeltaJSON struct {
	Tier    string `json:"tier"`
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Detail  string `json:"detail"`
}

type diffJSON struct {
	Ref     string          `json:"ref"`
	Tier    string          `json:"tier"`
	Deltas  []diffDeltaJSON `json:"deltas"`
	Draft   string          `json:"draft,omitempty"`
	Content string          `json:"draft_content,omitempty"`
	Warning string          `json:"warning,omitempty"`
}

// Run executes `rela migrate diff`.
func (c *MigrateDiffCmd) Run(ctx context.Context, svc *writeServices) error {
	old, err := schemaShapeAtRef(ctx, svc.Paths.SchemaPath, c.Ref)
	if err != nil {
		return err
	}
	live := metamodel.NewShapeProjection(svc.Meta)
	report := metamodel.CompareShapes(old, live)
	warning, err := recordedShapeWarning(ctx, svc, old)
	if err != nil {
		return err
	}

	var draft *datamigration.Draft
	if c.Write || c.Stdout {
		draft, err = datamigration.Generate(old, live, c.Description, time.Now())
		if err != nil {
			return err
		}
	}
	draftPath := ""
	if draft != nil && c.Write && !c.Stdout {
		if draftPath, err = writeDraft(svc, draft); err != nil {
			return err
		}
	}
	if out != nil && out.Format == "json" {
		content := ""
		if c.Stdout && draft != nil {
			content = string(draft.Content)
		}
		return printDiffJSON(c.Ref, report, diffJSON{Draft: draftPath, Content: content, Warning: warning})
	}
	printDiffText(c.Ref, report)
	if warning != "" {
		fmt.Println("\nnote: " + warning)
	}
	switch {
	case c.Stdout && draft != nil:
		fmt.Print("\n" + string(draft.Content))
	case draftPath != "":
		fmt.Printf("\nwrote %s — REVIEW the GUESS/TODO annotations, then run `rela migrate data`\n", draftPath)
	case (c.Write || c.Stdout) && draft == nil:
		fmt.Println("\nno change needing a migration — nothing drafted")
	case report.Tier() >= metamodel.TierDrift:
		fmt.Println("\nre-run with --write to draft a migration under migrations/")
	}
	return nil
}

// schemaShapeAtRef loads the schema (with includes) as committed at ref. A ref
// without the schema file yields an empty shape, so every type reads as added.
// The load skips config-syntax validation: an old ref may predate it.
func schemaShapeAtRef(ctx context.Context, schemaPath, ref string) (metamodel.ShapeProjection, error) {
	tree, err := git.OpenTreeFS(ctx, filepath.Dir(schemaPath), ref, cmdexec.Environ())
	if err != nil {
		return metamodel.ShapeProjection{}, err
	}
	if _, statErr := tree.Stat(schemaPath); errors.Is(statErr, iofs.ErrNotExist) {
		return metamodel.ShapeProjection{}, nil
	} else if statErr != nil {
		return metamodel.ShapeProjection{}, statErr
	}
	m, _, err := metamodel.LoadWithoutMigrationCheck(schemaPath, tree)
	if err != nil {
		return metamodel.ShapeProjection{}, fmt.Errorf("load %s at %s: %w", filepath.Base(schemaPath), ref, err)
	}
	shape := metamodel.NewShapeProjection(m)
	if err := checkShapeNames(shape); err != nil {
		return metamodel.ShapeProjection{}, fmt.Errorf("schema at %s: %w", ref, err)
	}
	return shape, nil
}

// checkShapeNames refuses a ref schema whose names or enum values hold a
// control character. The ref is not validated like the live schema, and a
// line break in a name would become an extra step in a drafted migration.
func checkShapeNames(p metamodel.ShapeProjection) error {
	var names []string
	for et, es := range p.Entities {
		names = append(names, et)
		names = append(names, es.Faces...)
		for prop, ps := range es.Properties {
			names = append(names, prop)
			names = append(names, ps.Values...)
		}
	}
	for rt, rs := range p.Relations {
		names = append(names, rt)
		names = append(names, rs.From...)
		names = append(names, rs.To...)
	}
	for t, vals := range p.Types {
		names = append(names, t)
		names = append(names, vals...)
	}
	for _, n := range names {
		if strings.ContainsFunc(n, unicode.IsControl) {
			return fmt.Errorf("name %q contains a control character", n)
		}
	}
	return nil
}

// recordedShapeWarning explains when the store's recorded shape is not the
// ref's shape, since `rela migrate data` resolves against the record.
func recordedShapeWarning(ctx context.Context, svc *writeServices, old metamodel.ShapeProjection) (string, error) {
	stored, _, ok, err := storedShape(ctx, svc)
	if err != nil || !ok {
		return "", err
	}
	if stored.Hash() == old.Hash() {
		return "", nil
	}
	return "the store's recorded data shape differs from this ref's schema; " +
		"`rela migrate gen` drafts from the recorded shape instead", nil
}

func writeDraft(svc *writeServices, draft *datamigration.Draft) (string, error) {
	dir := filepath.Join(svc.Paths.Root, datamigration.MigrationsDir)
	if err := svc.FS.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(dir, draft.FileName)
	if _, err := svc.FS.Stat(target); err == nil {
		return "", fmt.Errorf("refusing to overwrite existing %s", target)
	} else if !errors.Is(err, iofs.ErrNotExist) {
		return "", err
	}
	if err := svc.FS.WriteFile(target, draft.Content, 0o644); err != nil {
		return "", err
	}
	return filepath.Join(datamigration.MigrationsDir, draft.FileName), nil
}

func printDiffText(ref string, report metamodel.ShapeReport) {
	if len(report.Deltas) == 0 {
		fmt.Printf("no schema shape change against %s\n", ref)
		return
	}
	fmt.Printf("schema shape changes against %s (overall: %s)\n", ref, report.Tier())
	for _, tier := range []metamodel.ShapeTier{metamodel.TierMigration, metamodel.TierDrift, metamodel.TierAdditive} {
		deltas := report.ByTier(tier)
		if len(deltas) == 0 {
			continue
		}
		fmt.Printf("\n%s:\n", tier)
		for _, d := range deltas {
			fmt.Printf("  %-28s %s\n", d.Kind, d.Detail)
		}
	}
}

func printDiffJSON(ref string, report metamodel.ShapeReport, out diffJSON) error {
	out.Ref, out.Tier, out.Deltas = ref, report.Tier().String(), []diffDeltaJSON{}
	for _, d := range report.Deltas {
		out.Deltas = append(out.Deltas, diffDeltaJSON{
			Tier: d.Tier.String(), Kind: d.Kind, Subject: d.Subject, Detail: d.Detail,
		})
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
