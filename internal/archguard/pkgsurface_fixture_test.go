package archguard

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"strings"
	"testing"
)

// fixtureImporter type-checks fixture packages from source.
type fixtureImporter struct {
	fset *token.FileSet
	srcs map[string]string
	done map[string]*types.Package
}

// Import type-checks path from its fixture source, once.
func (f *fixtureImporter) Import(path string) (*types.Package, error) {
	if p, ok := f.done[path]; ok {
		return p, nil
	}
	src, ok := f.srcs[path]
	if !ok {
		return nil, fmt.Errorf("no fixture source for %s", path)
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

// fixtureDeps are the packages every fixture may import: a forbidden
// store, an allowlisted entity package that reaches it, and small stand-ins
// for the standard library packages the fixtures name, so no subtest
// type-checks the real ones.
var fixtureDeps = map[string]string{
	"context": `package context
type Context interface{ Done() <-chan struct{} }
`,
	"iter": `package iter
type Seq[V any] func(yield func(V) bool)
`,
	"sync/atomic": `package atomic
type Pointer[T any] struct{ v *T }
`,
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
	modulePath + "/internal/entity": {reason: "fixture value types", types: []string{"Clean", "Leaky"}},
}

// checkFixture type-checks src as a package under pkg/ and returns the
// violations of its exported surface.
func checkFixture(t *testing.T, src string) []string {
	t.Helper()
	srcs := map[string]string{modulePath + "/pkg/fixture": src}
	maps.Copy(srcs, fixtureDeps)
	fset := token.NewFileSet()
	imp := &fixtureImporter{fset: fset, srcs: srcs, done: map[string]*types.Package{}}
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
	const head = "package fixture\nimport (\n\t\"context\"\n\t\"iter\"\n\t\"sync/atomic\"\n\t\"github.com/Sourcehaven-BV/rela/internal/store\"\n" +
		"\t\"github.com/Sourcehaven-BV/rela/internal/entity\"\n)\nvar _ context.Context\n" +
		"var _ store.ID\nvar _ entity.Clean\nvar _ iter.Seq[int]\nvar _ atomic.Pointer[int]\n"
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
			"bind an identity"},
		{"named identity binder", "type Binder func(ctx context.Context) (context.Context, error)\n",
			"bind an identity"},
		{"binder variant", "func Wrap(ctx context.Context, n string) (context.Context, func()) " +
			"{ return ctx, nil }\n", "bind an identity"},
		{"stdlib generic result", "func All() iter.Seq[store.Store] { return nil }\n", "internal/store.Store"},
		{"stdlib generic field", "type S struct{ P atomic.Pointer[store.Store] }\n", "internal/store.Store"},
		{"any result", "func R() any { return nil }\n", "any in exported result"},
		{"named any after a param", "type AnyVal any\nfunc Take(v AnyVal) {}\nfunc Get() AnyVal { return nil }\n",
			"any in exported result"},
		{"secret byte field", "type S struct{ Password []byte }\n", "holds a secret"},
		{"secret pointer field", "type S struct{ Secret *string }\n", "holds a secret"},
		{"secret map field", "type S struct{ Tokens map[string]string }\n", "holds a secret"},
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
