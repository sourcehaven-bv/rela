package archguard

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

// fixtureImporter type-checks fixture packages from source. Paths it has
// no source for come from the standard library.
type fixtureImporter struct {
	fset *token.FileSet
	srcs map[string]string
	done map[string]*types.Package
	std  types.Importer
}

// Import type-checks path from its fixture source, once.
func (f *fixtureImporter) Import(path string) (*types.Package, error) {
	if p, ok := f.done[path]; ok {
		return p, nil
	}
	src, ok := f.srcs[path]
	if !ok {
		return f.std.Import(path)
	}
	file, err := parser.ParseFile(f.fset, path+".go", src, 0)
	if err != nil {
		return nil, err
	}
	conf := types.Config{Importer: f}
	p, err := conf.Check(path, f.fset, []*ast.File{file}, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	f.done[path] = p
	return p, nil
}

// fixtureDeps are the internal packages every fixture may import: a
// forbidden store and an allowlisted entity package that reaches it.
var fixtureDeps = map[string]string{
	modulePath + "/internal/store": `package store
type Store interface{ Get(id string) (string, error) }
type Reader interface{ Count() int }
type ID string
type Num int
type Constraint interface{ ~int }
`,
	modulePath + "/internal/entity": `package entity
import "github.com/Sourcehaven-BV/rela/internal/store"
type Clean struct{ Title string }
type Leaky struct{ S store.Store }
`,
}

// fixtureAllow allowlists the fixture's entity package.
var fixtureAllow = map[string]closureAllow{
	modulePath + "/internal/entity": {reason: "fixture value types"},
}

// checkFixture type-checks src as a package under pkg/ and returns the
// violations of its exported surface.
func checkFixture(t *testing.T, src string) []string {
	t.Helper()
	srcs := map[string]string{modulePath + "/pkg/fixture": src}
	for k, v := range fixtureDeps {
		srcs[k] = v
	}
	fset := token.NewFileSet()
	imp := &fixtureImporter{fset: fset, srcs: srcs, done: map[string]*types.Package{},
		std: importer.ForCompiler(fset, "source", nil)}
	pkg, err := imp.Import(modulePath + "/pkg/fixture")
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := imp.Import("context")
	if err != nil {
		t.Fatal(err)
	}
	c := newSurfaceCheck(ctx.Scope().Lookup("Context").Type(), fixtureAllow, map[string]string{}, map[string]string{})
	return c.check(pkg)
}

// TestPkgSurfaceFixtures pins that every evasion route reaches the walker:
// each fixture hides a forbidden type behind one route and must fail.
func TestPkgSurfaceFixtures(t *testing.T) {
	t.Parallel()
	const head = "package fixture\nimport (\n\t\"context\"\n\t\"github.com/Sourcehaven-BV/rela/internal/store\"\n" +
		"\t\"github.com/Sourcehaven-BV/rela/internal/entity\"\n)\nvar _ context.Context\n" +
		"var _ store.ID\nvar _ entity.Clean\n"
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"clean", "type T struct{ E entity.Clean }\nfunc P(x any) {}\n", ""},
		{"alias", "type A = store.Store\n", "internal/store.Store"},
		{"generic alias type argument", "type L[T any] = []T\nvar V L[store.ID]\n", "internal/store.ID"},
		{"second generic instance", "type B[T any] struct{ X T }\nvar A B[int]\nvar C B[store.ID]\n",
			"internal/store.ID"},
		{"embedded interface", "type I interface{ store.Reader }\n", "internal/store.Reader"},
		{"embedded struct", "type S struct{ store.Store }\n", "internal/store.Store"},
		{"func field", "type S struct{ F func() store.Store }\n", "internal/store.Store"},
		{"generic constraint", "func G[T store.Constraint](t T) {}\n", "internal/store.Constraint"},
		{"generic type constraint", "type G[T store.Constraint] struct{}\n", "internal/store.Constraint"},
		{"union term", "type U interface{ ~string | store.Num }\nfunc G[T U]() {}\n", "internal/store.Num"},
		{"method receiver type", "type R struct{}\nfunc (R) M() store.ID { return \"\" }\n", "internal/store.ID"},
		{"unexported result type", "type impl struct{ S store.Store }\nfunc New() *impl { return nil }\n",
			"internal/store.Store"},
		{"through an allowed package", "func L() entity.Leaky { return entity.Leaky{} }\n", "internal/store.Store"},
		{"identity binder", "func WithBinder(b func(context.Context) (context.Context, error)) {}\n",
			"identity binder"},
		{"named identity binder", "type Binder func(ctx context.Context) (context.Context, error)\n",
			"identity binder"},
		{"any result", "func R() any { return nil }\n", "any in exported result"},
		{"any field", "type S struct{ V map[string]any }\n", "any in exported field"},
		{"secret field", "type S struct{ APIToken string }\n", "holds a secret"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := strings.Join(checkFixture(t, head+tc.src), "\n")
			if tc.want == "" {
				if got != "" {
					t.Errorf("want no violation, got:\n%s", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("want a violation naming %q, got:\n%s", tc.want, got)
			}
		})
	}
}
