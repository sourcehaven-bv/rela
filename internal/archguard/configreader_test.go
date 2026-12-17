package archguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// configReaderRoots are the trees whose config reads must go through the
// project's config loader, the seam the config pipeline (FEAT-39K5JBN) builds
// on. A direct read sees the host's files, not what the pipeline built.
var configReaderRoots = []string{"internal", "pkg", "cmd"}

var configReaderGuard = guard{
	what: "direct config file read",
	list: "configReaderAllowlist",
	advice: "read schema.yaml and acl.yaml through the project's config loader " +
		"(appbuild's configLoader, readServices.Config) so every reader sees the config the " +
		"pipeline built. If you only moved an existing read between files, move its allowlist entry with it",
}

// configReads returns the position of every call to acl.LoadPolicy or to a
// metamodel.Load* function, the two loaders that read a file path directly.
func configReads(fset *token.FileSet, file *ast.File) []token.Position {
	var reads []token.Position
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		if (pkg.Name == "acl" && sel.Sel.Name == "LoadPolicy") ||
			(pkg.Name == "metamodel" && strings.HasPrefix(sel.Sel.Name, "Load")) {

			reads = append(reads, fset.Position(sel.Sel.Pos()))
		}
		return true
	})
	return reads
}

// TestNoNewDirectConfigReads pins every direct schema and policy read to
// configReaderAllowlist. It shrinks when the pipeline result becomes the
// one read seam.
func TestNoNewDirectConfigReads(t *testing.T) {
	t.Parallel()
	got := scanTree(t, repoRoot, configReaderRoots, configReads)
	if len(got) == 0 {
		t.Fatal("scanned no direct config reads at all; the walk is probably rooted wrong")
	}
	checkAllowlist(t, configReaderGuard, got, configReaderAllowlist)
}

func TestConfigReaderAllowlist_HasReasons(t *testing.T) {
	t.Parallel()
	checkReasons(t, configReaderAllowlist)
}

func TestConfigReads(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		want int
	}{
		{"policy from a path", `_, _ = acl.LoadPolicy(path)`, 1},
		{"policy from bytes", `_, _ = acl.ParsePolicy(data, name)`, 0},
		{"metamodel loader", `_, _ = metamodel.LoadWithFS(fs, path)`, 1},
		{"metamodel parse", `_, _ = metamodel.Parse(data)`, 0},
		{"config loader", `_, _ = cfg.Load(ctx, "acl.yaml")`, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := "package p\nfunc f() {\n" + tc.body + "\n}\n"
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "x.go", src, 0)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if got := configReads(fset, file); len(got) != tc.want {
				t.Errorf("reads = %v, want %d", got, tc.want)
			}
		})
	}
}
