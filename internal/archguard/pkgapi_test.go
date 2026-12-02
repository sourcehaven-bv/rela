package archguard

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
)

// modulePath is the module every pkg package lives under.
const modulePath = "github.com/Sourcehaven-BV/rela"

// pkgAPIGolden is where the public API snapshot of each pkg package lives.
const pkgAPIGolden = "testdata/pkgapi"

// TestPkgAPISnapshot pins the exported Go API of every package under pkg/
// (DEC-QN21QLD). The snapshot also expands every named type the API reaches
// in another package, so a change to the target of an alias, or to a struct
// a public field uses, shows up as an API change. Run with
// PKGAPI_UPDATE=1 to rewrite the golden files after a deliberate change.
func TestPkgAPISnapshot(t *testing.T) {
	t.Parallel()
	exports := exportData(t, modulePath+"/pkg/...")
	imp := importer.ForCompiler(token.NewFileSet(), "gc", func(path string) (io.ReadCloser, error) {
		f, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(f)
	})
	var pkgs []string
	for p := range exports {
		if strings.HasPrefix(p, modulePath+"/pkg/") {
			pkgs = append(pkgs, p)
		}
	}
	sort.Strings(pkgs)
	if len(pkgs) == 0 {
		t.Fatal("no packages under pkg/")
	}
	update := os.Getenv("PKGAPI_UPDATE") == "1"
	want := map[string]bool{}
	for _, path := range pkgs {
		pkg, err := imp.Import(path)
		if err != nil {
			t.Fatalf("import %s: %v", path, err)
		}
		name := strings.ReplaceAll(strings.TrimPrefix(path, modulePath+"/"), "/", "_") + ".txt"
		want[name] = true
		got := describeAPI(pkg)
		golden := filepath.Join(pkgAPIGolden, name)
		if update {
			writeGolden(t, golden, got)
			continue
		}
		b, err := os.ReadFile(golden)
		if err != nil {
			t.Errorf("%s: no API snapshot; run PKGAPI_UPDATE=1 go test -run TestPkgAPISnapshot ./internal/archguard", path)
			continue
		}
		if string(b) != got {
			t.Errorf("%s: public API changed (%s); review the change against the pkg/ compatibility "+
				"policy in DEC-QN21QLD, then run PKGAPI_UPDATE=1 go test -run TestPkgAPISnapshot ./internal/archguard\n%s",
				path, golden, firstDiff(string(b), got))
		}
	}
	entries, err := os.ReadDir(pkgAPIGolden)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, e := range entries {
		switch {
		case want[e.Name()]:
		case update:
			if err := os.Remove(filepath.Join(pkgAPIGolden, e.Name())); err != nil {
				t.Fatal(err)
			}
		default:
			t.Errorf("%s: snapshot of a package that no longer exists; delete it", e.Name())
		}
	}
}

// writeGolden writes one snapshot file.
func writeGolden(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// exportData builds pattern and its dependencies and returns the export
// data file of each package by import path. The go command must be the
// toolchain that built the test, or go/types cannot read the export data.
// GOFLAGS is cleared, so the snapshot does not depend on a job's build tags.
func exportData(t *testing.T, pattern string) map[string]string {
	t.Helper()
	env := append(os.Environ(), "GOFLAGS=")
	ver := exec.Command("go", "env", "GOVERSION")
	ver.Env = env
	v, err := ver.Output()
	if err != nil {
		t.Fatalf("go env GOVERSION: %v", err)
	}
	if got := strings.TrimSpace(string(v)); got != runtime.Version() {
		t.Fatalf("go on PATH is %s but the test was built with %s; run the test with the same toolchain", got, runtime.Version())
	}
	cmd := exec.Command("go", "list", "-export", "-deps", "-f", "{{.ImportPath}} {{.Export}}", pattern)
	cmd.Dir = repoRoot
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			t.Fatalf("go list -export: %v\n%s", err, exitErr.Stderr)
		}
		t.Fatalf("go list -export: %v", err)
	}
	m := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		path, file, ok := strings.Cut(sc.Text(), " ")
		if ok && file != "" {
			m[path] = file
		}
	}
	return m
}

// describeAPI lists the exported objects of pkg, then the definition of
// every named type outside pkg that they reach.
func describeAPI(pkg *types.Package) string {
	var b strings.Builder
	qual := func(p *types.Package) string { return p.Path() }
	scope := pkg.Scope()
	reached := map[*types.TypeName]bool{}
	var queue []*types.TypeName
	visit := func(t types.Type) {
		walkNamed(t, map[types.Type]bool{}, func(tn *types.TypeName) {
			if tn.Pkg() == nil || tn.Pkg() == pkg || isStdlib(tn.Pkg().Path()) || reached[tn] {
				return
			}
			reached[tn] = true
			queue = append(queue, tn)
		})
	}
	fmt.Fprintf(&b, "package %s\n\n", pkg.Path())
	for _, name := range scope.Names() {
		obj := scope.Lookup(name)
		if !obj.Exported() {
			continue
		}
		b.WriteString(describeObject(obj, qual))
		visit(obj.Type())
	}
	if len(queue) > 0 {
		b.WriteString("\n// Reached named types\n\n")
	}
	for len(queue) > 0 {
		slices.SortFunc(queue, func(a, c *types.TypeName) int {
			return strings.Compare(a.Pkg().Path()+"."+a.Name(), c.Pkg().Path()+"."+c.Name())
		})
		tn := queue[0]
		queue = queue[1:]
		b.WriteString(describeObject(tn, qual))
		visit(tn.Type())
	}
	return b.String()
}

// isStdlib reports whether path is a standard library package, whose types
// the snapshot names but does not expand, so a Go upgrade does not churn it.
func isStdlib(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

// describeObject renders obj, and for a type its underlying type and its
// exported methods.
func describeObject(obj types.Object, qual types.Qualifier) string {
	tn, ok := obj.(*types.TypeName)
	if !ok {
		return types.ObjectString(obj, qual) + "\n"
	}
	var b strings.Builder
	prefix := ""
	if obj.Pkg() != nil {
		prefix = obj.Pkg().Path() + "."
	}
	if tn.IsAlias() {
		fmt.Fprintf(&b, "type %s%s = %s\n", prefix, tn.Name(), types.TypeString(tn.Type(), qual))
		return b.String()
	}
	fmt.Fprintf(&b, "type %s%s %s\n", prefix, tn.Name(), types.TypeString(tn.Type().Underlying(), qual))
	if named, ok := tn.Type().(*types.Named); ok {
		ms := types.NewMethodSet(types.NewPointer(named))
		for sel := range ms.Methods() {
			m := sel.Obj()
			if m.Exported() {
				fmt.Fprintf(&b, "\t%s\n", types.ObjectString(m, qual))
			}
		}
	}
	return b.String()
}

// walkNamed calls f for every named type t refers to.
func walkNamed(t types.Type, seen map[types.Type]bool, f func(*types.TypeName)) {
	if t == nil || seen[t] {
		return
	}
	seen[t] = true
	switch t := t.(type) {
	case *types.Alias:
		f(t.Obj())
		walkNamed(types.Unalias(t), seen, f)
	case *types.Named:
		f(t.Obj())
		for arg := range t.TypeArgs().Types() {
			walkNamed(arg, seen, f)
		}
		walkNamed(t.Underlying(), seen, f)
		for m := range t.Methods() {
			if m.Exported() {
				walkNamed(m.Type(), seen, f)
			}
		}
	case *types.Pointer:
		walkNamed(t.Elem(), seen, f)
	case *types.Slice:
		walkNamed(t.Elem(), seen, f)
	case *types.Array:
		walkNamed(t.Elem(), seen, f)
	case *types.Map:
		walkNamed(t.Key(), seen, f)
		walkNamed(t.Elem(), seen, f)
	case *types.Chan:
		walkNamed(t.Elem(), seen, f)
	case *types.Signature:
		walkNamed(t.Params(), seen, f)
		walkNamed(t.Results(), seen, f)
	case *types.Tuple:
		for v := range t.Variables() {
			walkNamed(v.Type(), seen, f)
		}
	case *types.Struct:
		for fld := range t.Fields() {
			if fld.Exported() || fld.Embedded() {
				walkNamed(fld.Type(), seen, f)
			}
		}
	case *types.Interface:
		for m := range t.Methods() {
			walkNamed(m.Type(), seen, f)
		}
	}
}

// firstDiff shows the first differing line of want and got.
func firstDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := range max(len(w), len(g)) {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl {
			return fmt.Sprintf("line %d:\n- %s\n+ %s", i+1, wl, gl)
		}
	}
	return ""
}
