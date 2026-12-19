//go:build sqlite

package localbackend

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/localproject"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp/document"
)

// NewPreview creates a standalone document using only the project's
// declarative config and an explicitly selected synthetic fixture directory.
// A blank fixture path means no data, never the source project's records.
func NewPreview(ctx context.Context, dir, data, dest string, info document.Preview) error {
	stage, err := os.MkdirTemp("", "rela-preview-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	queue := []string{"schema.yaml", "app.yaml"}
	seen := map[string]bool{}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if seen[name] {
			continue
		}
		seen[name] = true
		b, e := root.ReadFile(name)
		if e != nil {
			return e
		}
		if name != "app.yaml" {
			includes, incErr := document.Includes(b)
			if incErr != nil {
				return incErr
			}
			queue = append(queue, includes...)
		}
		cleaned, cleanErr := document.PreviewYAML(name, b)
		if cleanErr != nil {
			return fmt.Errorf("%s: %w", name, cleanErr)
		}
		if e := stageFile(stage, name, cleaned); e != nil {
			return e
		}
	}
	if data != "" {
		if stageErr := stageFixtures(stage, data); stageErr != nil {
			return stageErr
		}
	}
	raw, err := json.Marshal(info)
	if err != nil {
		return err
	}
	if err := NewDocument(ctx, stage, dest); err != nil {
		return err
	}
	if err := storeDocumentConfig(ctx, dest, "preview.json", raw); err != nil {
		localproject.RemoveDatabaseFiles(dest)
		return err
	}
	return nil
}

func stageFile(stage, name string, b []byte) error {
	root, err := os.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer root.Close()
	const dirMode, fileMode = 0o700, 0o600
	dst := filepath.FromSlash(name)
	if err := root.MkdirAll(filepath.Dir(dst), dirMode); err != nil {
		return err
	}
	return root.WriteFile(dst, b, fileMode)
}

func stageFixtures(stage, data string) error {
	root, err := os.OpenRoot(data)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err = root.Stat("entities"); err != nil {
		return err
	}
	return fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("preview fixture symlink: %s", path)
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || (!strings.Contains(path, "/") && path != "entities" && path != "relations") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.Contains(path, "/") || !d.Type().IsRegular() || !strings.HasSuffix(path, ".md") || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		b, e := root.ReadFile(path)
		if e != nil {
			return e
		}
		return stageFile(stage, path, b)
	})
}
