package configpipe

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"gopkg.in/yaml.v3"
)

// Source reads the host's config files by project-relative name. Absence is
// an [fs.ErrNotExist]-compatible error.
type Source interface {
	Load(ctx context.Context, name string) ([]byte, error)
}

// HostFiles are the files the pipeline owns, besides schema includes.
var HostFiles = []string{
	"schema.yaml", "app.yaml", "acl.yaml", "flows.yaml", "schedules.yaml", "mail-templates.yaml",
}

// HostStepName is the name of the step that reads the host's own files.
const HostStepName = "host"

// HostStep adds the host's own config files to the set: the files in
// [HostFiles] that exist, and every schema include they name, recursively.
type HostStep struct {
	src Source
}

// NewHostStep returns the host step reading from src.
//
// Nil: rejected — the host step has nothing to read without a source.
func NewHostStep(src Source) (*HostStep, error) {
	if src == nil {
		return nil, errors.New("configpipe.NewHostStep: source is required")
	}
	return &HostStep{src: src}, nil
}

// Name is [HostStepName].
func (*HostStep) Name() string { return HostStepName }

// Trust is [Trusted]: the host's own files are reported, never gated.
func (*HostStep) Trust() Trust { return Trusted }

// Apply reads the host files into files.
func (h *HostStep) Apply(ctx context.Context, files *Files) error {
	for _, name := range HostFiles {
		data, ok, err := h.load(ctx, name)
		if err != nil {
			return err
		}
		if ok {
			files.Set(name, data)
		}
	}
	schema, ok := files.Get("schema.yaml")
	if !ok {
		return nil
	}
	return h.addIncludes(ctx, files, "schema.yaml", schema, map[string]bool{"schema.yaml": true})
}

func (h *HostStep) load(ctx context.Context, name string) (data []byte, found bool, err error) {
	data, err = h.src.Load(ctx, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", name, err)
	}
	return data, true, nil
}

// addIncludes adds the files a schema file includes. Include paths are
// relative to the project root, as the metamodel loader resolves them.
func (h *HostStep) addIncludes(
	ctx context.Context, files *Files, from string, data []byte, seen map[string]bool,
) error {
	var head struct {
		Includes []string `yaml:"includes"`
	}
	if err := yaml.Unmarshal(data, &head); err != nil {
		return fmt.Errorf("read includes of %s: %w", from, err)
	}
	for _, name := range head.Includes {
		if seen[name] {
			continue
		}
		seen[name] = true
		inc, ok, err := h.load(ctx, name)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%s includes %s, which does not exist", from, name)
		}
		files.SetSchemaInclude(name, inc)
		if err := h.addIncludes(ctx, files, name, inc, seen); err != nil {
			return err
		}
	}
	return nil
}
