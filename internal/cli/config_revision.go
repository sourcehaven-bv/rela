package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/cmdexec"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/configpipe"
	"github.com/Sourcehaven-BV/rela/internal/configtree"
	"github.com/Sourcehaven-BV/rela/internal/git"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/output"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

type configRevisionReport struct {
	Ref     string              `json:"ref"`
	Tier    string              `json:"tier"`
	Deltas  []revisionDelta     `json:"deltas"`
	Changes []configtree.Change `json:"changes"`
}

type revisionDelta struct {
	Tier    string `json:"tier"`
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
}

func (c *ConfigDiffCmd) revisionDiff(ctx context.Context, svc *readServices, live *configpipe.Files) error {
	tree, err := git.OpenTreeFS(ctx, svc.Paths.Root, c.Ref, cmdexec.Environ())
	if err != nil {
		return err
	}
	host, err := configpipe.NewHostStep(config.NewFSLoader(tree, svc.Paths.Root))
	if err != nil {
		return err
	}
	before := configpipe.NewFiles()
	if err = host.Apply(ctx, before); err != nil {
		return fmt.Errorf("load configuration at %s: %w", c.Ref, err)
	}
	for _, files := range []*configpipe.Files{before, live} {
		if _, ok := files.Get("schema.yaml"); !ok {
			return fmt.Errorf("config diff requires schema.yaml at %s and in the working tree", c.Ref)
		}
	}
	changes, problems := live.ChangesSince(before)
	if len(problems) > 0 {
		return fmt.Errorf("incomplete configuration comparison: %s", strings.Join(problems, "; "))
	}
	old, err := configShape(ctx, before, svc.Paths.Root)
	if err != nil {
		return fmt.Errorf("load schema at %s: %w", c.Ref, err)
	}
	current, err := configShape(ctx, live, svc.Paths.Root)
	if err != nil {
		return fmt.Errorf("load working schema: %w", err)
	}
	report := metamodel.CompareShapes(old, current)
	result := configRevisionReport{
		Ref: c.Ref, Tier: report.Tier().String(), Deltas: []revisionDelta{}, Changes: c.filterChanges(changes),
	}
	if result.Changes == nil {
		result.Changes = []configtree.Change{}
	}
	for _, d := range report.Deltas {
		result.Deltas = append(result.Deltas, revisionDelta{Tier: d.Tier.String(), Kind: d.Kind, Subject: d.Subject})
	}
	if out.Format == output.FormatJSON {
		return writeConfigJSON(result)
	}
	out.WriteMessage("Schema compatibility against %s  %s", result.Ref, result.Tier)
	for _, d := range result.Deltas {
		out.WriteMessage("%-16s %-25s %s", d.Tier, d.Kind, d.Subject)
	}
	writeConfigChanges(result.Changes)
	return nil
}

// configShape uses the same captured bytes as the path comparison on both
// sides. A running project can also have generated types absent from Git.
func configShape(ctx context.Context, files *configpipe.Files, root string) (metamodel.ShapeProjection, error) {
	const dirMode, fileMode = 0700, 0600
	fs := storage.NewMemFS()
	for _, name := range files.Names() {
		path := filepath.Join(root, name)
		data, _ := files.Get(name)
		if err := fs.MkdirAll(filepath.Dir(path), dirMode); err != nil {
			return metamodel.ShapeProjection{}, err
		}
		if err := fs.WriteFile(path, data, fileMode); err != nil {
			return metamodel.ShapeProjection{}, err
		}
	}
	m, _, err := metamodel.NewFSLoader(fs, filepath.Join(root, "schema.yaml")).Load(ctx)
	if err != nil {
		return metamodel.ShapeProjection{}, err
	}
	return metamodel.NewShapeProjection(m), nil
}
