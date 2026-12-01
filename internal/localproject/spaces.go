package localproject

import (
	"context"

	"gopkg.in/yaml.v3"
)

// Space is one space declared in data-entry.yaml, as the menu shows it.
type Space struct {
	ID    string `yaml:"id"`
	Label string `yaml:"label"`
}

// configLoader reads one of a project's config files.
type configLoader interface {
	Load(ctx context.Context, name string) ([]byte, error)
}

// Spaces reads the spaces declared in the project's data-entry.yaml.
func (p *Project) Spaces(ctx context.Context) []Space {
	return spaces(ctx, p.svc.ProjectFiles())
}

// spaces reads the spaces declared in data-entry.yaml. A project with no
// file, no spaces or an unreadable file gets none: the menu is a shortcut,
// and the SPA reports config errors itself. Spaces without an id are left
// out.
func spaces(ctx context.Context, files configLoader) []Space {
	if files == nil {
		return nil
	}
	data, err := files.Load(ctx, "data-entry.yaml")
	if err != nil {
		return nil
	}
	var cfg struct {
		Spaces []Space `yaml:"spaces"`
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil
	}
	return spacesWithID(cfg.Spaces)
}

// spacesWithID keeps the spaces that have an id.
func spacesWithID(in []Space) []Space {
	out := in[:0]
	for _, s := range in {
		if s.ID != "" {
			out = append(out, s)
		}
	}
	return out
}
