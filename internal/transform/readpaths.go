package transform

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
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
// its command unchanged, and may not name {project}.
func projectCommand(projectRoot string, def Def) (command, readOnly []string, err error) {
	if len(def.Read) == 0 {
		if slices.ContainsFunc(def.Command, usesProject) {
			return nil, nil, fmt.Errorf("command uses %s but lists no read path",
				metamodel.TransformProjectPlaceholder)
		}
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

func usesProject(arg string) bool {
	return strings.Contains(arg, metamodel.TransformProjectPlaceholder)
}

// ResolveReadPaths resolves a transform's read paths under projectRoot on the
// host disk, where the sandbox binds them from; files a packaged project
// keeps only in its database are not found. It returns the symlink-resolved
// root and each path as an absolute path under it. A path is refused when it
// fails [metamodel.CheckTransformReadPath], is missing, passes through a
// symlink, lies in or holds a nested project, or holds a dot-named entry.
// The checks and the later bind are separate steps; only the operator can
// write the project, so a swap in between is not guarded against.
func ResolveReadPaths(projectRoot string, read []string) (resolvedRoot string, paths []string, err error) {
	if projectRoot == "" {
		return "", nil, errors.New("sandbox.read needs a project directory")
	}
	resolvedRoot, err = filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return "", nil, fmt.Errorf("resolve project directory: %w", err)
	}
	walked := 0
	paths = make([]string, 0, len(read))
	for _, rel := range read {
		var abs string
		if abs, err = resolveReadPath(resolvedRoot, rel); err != nil {
			return "", nil, fmt.Errorf("sandbox.read %q: %w", rel, err)
		}
		if walked, err = checkReadTree(abs, walked); err != nil {
			return "", nil, fmt.Errorf("sandbox.read %q: %w", rel, err)
		}
		paths = append(paths, abs)
	}
	return resolvedRoot, paths, nil
}

// resolveReadPath checks one entry and returns its absolute path under root.
func resolveReadPath(root, rel string) (string, error) {
	canonical, err := metamodel.CheckTransformReadPath(rel)
	if err != nil {
		return "", err
	}
	abs := filepath.Join(root, filepath.FromSlash(canonical))
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("%w (sandbox.read needs the files on disk)", err)
	}
	if resolved != abs {
		return "", errors.New("passes through a symlink")
	}
	templates := filepath.Join(root, metamodel.TransformReadRoot)
	for dir := filepath.Dir(abs); ; dir = filepath.Dir(dir) {
		if marker := projectMarkerIn(dir); marker != "" {
			return "", fmt.Errorf("lies in a nested project (%q)", marker)
		}
		if dir == templates {
			return abs, nil
		}
	}
}

func projectMarkerIn(dir string) string {
	for _, name := range projectMarkers {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return filepath.Join(dir, name)
		}
	}
	return ""
}

// checkReadTree walks dir without following symlinks and refuses a
// dot-named entry, a project marker, or a running total of more than
// [maxReadEntries] entries over all read paths. It returns that total.
func checkReadTree(dir string, walked int) (int, error) {
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		walked++
		if walked > maxReadEntries {
			return fmt.Errorf("the read paths hold more than %d entries in total", maxReadEntries)
		}
		if p == dir {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			return fmt.Errorf("holds %q, whose name starts with \".\"", p)
		}
		if slices.Contains(projectMarkers, name) {
			return fmt.Errorf("holds %q, which marks a nested project", p)
		}
		return nil
	})
	return walked, err
}
