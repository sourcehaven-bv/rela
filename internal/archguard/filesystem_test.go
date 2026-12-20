package archguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// These layers consume project data. Backend implementations, process wiring
// and standalone tools own their filesystem access.
var filesystemRoots = strings.Fields(`
 internal/acl internal/affordances internal/analysis internal/app internal/autocascade
 internal/channels/filechannels internal/cli internal/comments/filecomments
 internal/datamigration/filemigstate internal/entitymanager internal/httpapi internal/lock
 internal/lua internal/mcp internal/metamodel internal/rollup internal/scheduler
 internal/script internal/state internal/store/fsstore internal/store/memstore
 internal/tracer internal/validator internal/visibility
`)

// A stream or an injected io/fs.FS already carries its authority. Guard the
// operations that take a host path, including references saved for later.
var hostPathOps = map[string][]string{
	"os": strings.Fields(`Chdir Chmod Chown Chtimes CopyFS Create CreateTemp DirFS Lchown Link Lstat
 Mkdir MkdirAll MkdirTemp Open OpenFile OpenInRoot OpenRoot ReadDir ReadFile Readlink
 Remove RemoveAll Rename Stat Symlink Truncate WriteFile`),
	"io/ioutil":     strings.Fields("ReadDir ReadFile TempDir TempFile WriteFile"),
	"path/filepath": strings.Fields("EvalSymlinks Glob Walk WalkDir"),
}

func hostPathAccess(fset *token.FileSet, file *ast.File) []token.Position {
	var hits []token.Position
	names := map[string][]string{}
	for _, imp := range file.Imports {
		pkg, err := strconv.Unquote(imp.Path.Value)
		if err != nil || hostPathOps[pkg] == nil {
			continue
		}
		name := path.Base(pkg)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "." {
			hits = append(hits, fset.Position(imp.Pos()))
			continue
		}
		names[name] = hostPathOps[pkg]
	}
	if len(names) == 0 {
		return hits
	}
	for sel := range ast.Preorder(file) {
		expr, ok := sel.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		id, ok := expr.X.(*ast.Ident)
		if ok && slices.Contains(names[id.Name], expr.Sel.Name) {
			hits = append(hits, fset.Position(expr.Pos()))
		}
	}
	return hits
}

func TestFilesystemBoundary(t *testing.T) {
	g := guard{
		what:   "direct filesystem access",
		list:   "filesystemAllowlist",
		advice: "use storage/rooted for project keys",
	}
	got := scanTree(t, repoRoot, filesystemRoots, hostPathAccess)
	checkReasons(t, filesystemAllowlist)
	checkAllowlist(t, g, got, filesystemAllowlist)
}

func TestFilesystemBoundaryMatcher(t *testing.T) {
	const src = `package example
import (
 disk "os"
 "io/ioutil"
 "path/filepath"
 "io"
)
var read = disk.ReadFile
var walk = filepath.WalkDir
var write = ioutil.WriteFile
var _ = disk.ErrNotExist
var _ = io.ReadAll
var _ = other.Open
var _ = filepath.Join
`
	cases := map[string]int{
		src:                              3,
		`package example; import . "os"`: 1,
		"package example; import o `os`; var f=o.Open": 1,
	}
	for source, want := range cases {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "example.go", source, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := hostPathAccess(fset, file); len(got) != want {
			t.Errorf("%s: got %v, want %d", source, got, want)
		}
	}
}

var filesystemAllowlist = map[string]allowed{
	"internal/acl/policy.go":             {1, "operator policy file"},
	"internal/cli/acl_expect.go":         {1, "expectations file supplied on the command line"},
	"internal/cli/attach.go":             {1, "expand user-supplied upload glob"},
	"internal/cli/audit.go":              {3, "read local audit logs"},
	"internal/cli/channel.go":            {1, "read message input from a user path"},
	"internal/cli/channel_file.go":       {5, "local upload and atomic download"},
	"internal/cli/classification.go":     {3, "classification overlay and rename input"},
	"internal/cli/create.go":             {1, "body file supplied by the user"},
	"internal/cli/db_importfs_sqlite.go": {1, "check SQLite sidecar files"},
	"internal/cli/graph.go":              {1, "write DOT output to a user path"},
	"internal/cli/identity.go":           {1, "identity input file"},
	"internal/cli/records.go":            {1, "record import source"},
	"internal/cli/render.go":             {1, "explicit output file"},
	"internal/cli/test.go":               {2, "check symlink containment of test scripts"},
	"internal/cli/update.go":             {2, "body and row input files"},
	"internal/cli/validate.go":           {2, "check app and channel configuration"},
	"internal/cli/validate_flows.go":     {1, "detect optional flows configuration"},
	"internal/httpapi/commands.go":       {4, "resolve and serve command artifacts"},
	"internal/httpapi/conflict_gate.go":  {1, "resolve symlinks before comparing paths"},
	"internal/lua/output.go":             {3, "legacy script output directory and files"},
	"internal/lua/runtime.go":            {1, "explicit host script entry point"},
	"internal/mcp/tools_lua.go":          {1, "enumerate project scripts"},
}
