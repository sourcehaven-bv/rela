package document

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Sourcehaven-BV/rela/internal/localproject"
)

// Preview records the source of a disposable document. It is not a signature.
type Preview struct {
	Repository    string `json:"repository,omitempty"`
	PR            int    `json:"pr,omitempty"`
	Commit        string `json:"commit,omitempty"`
	RuntimePR     int    `json:"runtimePR,omitempty"`
	RuntimeCommit string `json:"runtimeCommit,omitempty"`
	Instructions  string `json:"instructions,omitempty"`
}

// Info describes a project before the host starts services.
type Info struct {
	App     []byte
	Preview *Preview
}

// Inspect reads a closed folder or document before opening it for editing.
// No migrations, project code or background work run during inspection.
func Inspect(ctx context.Context, path string) (Info, error) {
	path, err := localproject.CanonicalPath(path)
	if err != nil {
		return Info{}, err
	}
	doc := IsDocument(path)
	if !doc {
		_, paths, discoverErr := localproject.DiscoverProject(path)
		if discoverErr != nil {
			return Info{}, discoverErr
		}
		path = paths.Root
	}
	files, err := localproject.InspectFiles(ctx, path)
	if err != nil {
		return Info{}, err
	}
	var info Info
	if raw, ok := files["preview.json"]; ok {
		if !doc {
			return Info{}, errors.New("preview must be a standalone document")
		}
		var p Preview
		if err := json.Unmarshal(raw, &p); err != nil {
			return Info{}, err
		}
		if err := checkPreview(files); err != nil {
			return Info{}, err
		}
		info.Preview = &p
	}
	for _, name := range []string{"app.yaml", "data-entry.yaml"} {
		if !doc {
			data, readErr := os.ReadFile(filepath.Join(path, name))
			if readErr == nil {
				info.App = data
				return info, nil
			}
			if !errors.Is(readErr, fs.ErrNotExist) {
				return Info{}, readErr
			}
		}
		if data, ok := files[name]; ok {
			info.App = data
			return info, nil
		}
	}
	return info, nil
}

func checkPreview(files map[string][]byte) error {
	queue := []string{"schema.yaml", "app.yaml"}
	seen := map[string]bool{"preview.json": true}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if seen[name] {
			continue
		}
		seen[name] = true
		raw := files[name]
		b, err := PreviewYAML(name, raw)
		if err != nil || !bytes.Equal(b, raw) {
			return fmt.Errorf("invalid preview configuration %q", name)
		}
		if name != "app.yaml" {
			includes, incErr := Includes(raw)
			if incErr != nil {
				return incErr
			}
			queue = append(queue, includes...)
		}
	}
	if len(files) != len(seen) {
		return errors.New("unexpected files in preview")
	}
	return nil
}
