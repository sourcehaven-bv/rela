package transform

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// maxReadEntries bounds the walk over one transform's read paths, so a huge
// tree under templates/ fails the run instead of stalling it.
const maxReadEntries = 4096

// projectMarkers are the file names that make a directory a rela project. A
// nested project under a read path would expose its data.
var projectMarkers = []string{"schema.yaml", "metamodel.yaml"}

// projectCommand returns def's command with {project} replaced and the
// absolute paths its sandbox may read. A transform without read paths runs
// its command unchanged.
func projectCommand(projectRoot string, def Def) (command, readOnly []string, err error) {
	if len(def.Read) == 0 {
		return def.Command, nil, nil
	}
	root, readOnly, err := ResolveReadPaths(projectRoot, def.Read)
	if err != nil {
		return nil, nil, err
	}
	command = slices.Clone(def.Command)
	for i, arg := range command {
		command[i] = strings.ReplaceAll(arg, metamodel.TransformProjectPlaceholder, root)
	}
	return command, readOnly, nil
}

// ResolveReadPaths resolves a transform's read paths under projectRoot. It
// returns the symlink-resolved root and each path as an absolute path under
// it. A path is refused when it fails [metamodel.CheckTransformReadPath],
// does not exist, passes through a symlink, or holds a dot-named entry or a
// nested project. Symlinks inside a path are allowed: in the Linux sandbox
// they resolve within its mount namespace, where unlisted targets are absent.
func ResolveReadPaths(projectRoot string, read []string) (string, []string, error) {
	if projectRoot == "" {
		return "", nil, errors.New("sandbox.read needs a project directory")
	}
	root, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return "", nil, fmt.Errorf("resolve project directory: %w", err)
	}
	walked := 0
	out := make([]string, 0, len(read))
	for _, rel := range read {
		canonical, err := metamodel.CheckTransformReadPath(rel)
		if err != nil {
			return "", nil, fmt.Errorf("sandbox.read %q: %w", rel, err)
		}
		abs := filepath.Join(root, filepath.FromSlash(canonical))
		resolved, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return "", nil, fmt.Errorf("sandbox.read %q: %w", rel, err)
		}
		if resolved != abs {
			return "", nil, fmt.Errorf("sandbox.read %q passes through a symlink", rel)
		}
		if walked, err = checkReadTree(abs, walked); err != nil {
			return "", nil, fmt.Errorf("sandbox.read %q: %w", rel, err)
		}
		out = append(out, abs)
	}
	return root, out, nil
}

// checkReadTree walks dir without following symlinks and refuses a
// dot-named entry, a project marker, or more than [maxReadEntries] entries
// in total. It returns the running entry count.
func checkReadTree(dir string, walked int) (int, error) {
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		walked++
		if walked > maxReadEntries {
			return fmt.Errorf("holds more than %d entries", maxReadEntries)
		}
		if p == dir {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			return fmt.Errorf("holds %s, whose name starts with \".\"", p)
		}
		if slices.Contains(projectMarkers, name) {
			return fmt.Errorf("holds %s, which marks a nested project", p)
		}
		return nil
	})
	return walked, err
}
