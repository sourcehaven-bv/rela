package archguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The local-app host (DEC-QN21QLD). pkg/relaapp opens a project for one
// local user: no read ACL, ungated commands, the principal from the
// environment. internal/localproject holds that wiring. A network host
// must never reach it, so these guards keep it behind pkg/relaapp.

const (
	relaappPath      = "github.com/Sourcehaven-BV/rela/pkg/relaapp"
	localprojectPath = "github.com/Sourcehaven-BV/rela/internal/localproject"
	localbackendPath = "github.com/Sourcehaven-BV/rela/pkg/localbackend"
	httpapiPath      = "github.com/Sourcehaven-BV/rela/internal/httpapi"
)

// localOnlyGuard is the failure vocabulary of the local-only helpers rule.
var localOnlyGuard = guard{
	what: "local-only httpapi helper reference",
	list: "localOnlyAllowlist",
	advice: "httpapi.EnvPrincipalResolver and httpapi.UngatedCommandAuthorizer trust the process " +
		"environment and run commands ungated, which only a single-user local host may do. " +
		"Open the project through pkg/relaapp instead",
}

// localOnlyAllowlist pins the references to the local-only httpapi helpers
// outside internal/httpapi. It may only shrink.
var localOnlyAllowlist = map[string]allowed{
	"pkg/localbackend/backend.go": {2, "the desktop composition root wiring the local app: desktop principal resolver " +
		"and ungated commands for the one local user"},
	"pkg/relaserver/main.go": {1, "$RELA_DATAENTRY_USER for a server without JWT; the server's ACL " +
		"still gates the principal it names"},
	"internal/docscapture/server.go": {1, "the in-process docs screenshot harness, on a throwaway " +
		"project with no network listener"},
}

// localOnlyRefs returns every httpapi.EnvPrincipalResolver and
// httpapi.UngatedCommandAuthorizer reference, under any import name.
func localOnlyRefs(fset *token.FileSet, file *ast.File) []token.Position {
	name := importName(file, httpapiPath)
	if name == "" {
		return nil
	}
	var found []token.Position
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || !isPkg(sel.X, name) {
			return true
		}
		if sel.Sel.Name == "EnvPrincipalResolver" || sel.Sel.Name == "UngatedCommandAuthorizer" {
			found = append(found, fset.Position(sel.Pos()))
		}
		return true
	})
	return found
}

func TestLocalOnlyHelpers_Allowlisted(t *testing.T) {
	t.Parallel()
	checkReasons(t, localOnlyAllowlist)
	checkAllowlist(t, localOnlyGuard, scanTree(t, repoRoot, scannedRoots, localOnlyRefs), localOnlyAllowlist)
}

// importsOf returns the import paths of every Go file under dir, test
// files included, keyed by repo-relative file path.
func importsOf(t *testing.T, dir string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(filepath.Join(repoRoot, dir), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(repoRoot, path)
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			out[filepath.ToSlash(rel)] = append(out[filepath.ToSlash(rel)], p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// within reports whether path is pkg or one of its subpackages.
func within(path, pkg string) bool {
	return path == pkg || strings.HasPrefix(path, pkg+"/")
}

// pkg/relaserver is the network host. It must never open a project the
// local way, not even in a test.
func TestRelaserverNeverOpensLocal(t *testing.T) {
	t.Parallel()
	for file, imports := range importsOf(t, "pkg/relaserver") {
		for _, imp := range imports {
			if within(imp, relaappPath) || within(imp, localprojectPath) || within(imp, localbackendPath) {
				t.Errorf("%s imports %s: the network server must not open a project as a local app", file, imp)
			}
		}
	}
}

// Only pkg/relaapp, its subpackages and the desktop composition root import
// internal/localproject. The desktop supplies the backend to
// relaapp.OpenLocal, so every local project is still served through the
// facade and its network guard.
func TestOnlyRelaappImportsLocalproject(t *testing.T) {
	t.Parallel()
	for _, root := range scannedRoots {
		for file, imports := range importsOf(t, root) {
			if strings.HasPrefix(file, "pkg/relaapp/") || strings.HasPrefix(file, "internal/localproject/") ||
				strings.HasPrefix(file, "pkg/localbackend/") {

				continue
			}
			for _, imp := range imports {
				if within(imp, localprojectPath) {
					t.Errorf("%s imports internal/localproject; open a local project through pkg/relaapp", file)
				}
			}
		}
	}
}
