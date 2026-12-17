package httpapi

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// outsideAPIRoutes are the registered patterns the API gate does not cover,
// with the reason. A new one fails [TestRouterWalk_EveryRegisteredRouteHasAProbe]
// until someone decides here how it treats a caller in proposal mode.
var outsideAPIRoutes = map[string]string{
	"/api/":               "mounts the inner mux, whose own patterns are checked",
	"/":                   "the UI shell; its only method of its own is a CalDAV discovery PROPFIND",
	"/static/":            "embedded files",
	"/_custom/":           "operator files; reads only",
	"/.well-known/caldav": "a redirect",
	"POST /webhooks/idp":  "the identity provider signs the body; no client principal is attached",
	"POST /hooks/{hookID}": "checks the write mode itself; " +
		"TestWriteMode_WebhookRefuses covers it",
}

// TestRouterWalk_EveryRegisteredRouteHasAProbe fails when a pattern a mux
// gets has no probe in routerWalkProbes, so the tests that walk the probes
// see every route. The patterns come from the registration calls. A real mux
// with those patterns decides which one each probe reaches.
func TestRouterWalk_EveryRegisteredRouteHasAProbe(t *testing.T) {
	patterns := registeredPatterns(t)
	mux := http.NewServeMux()
	for _, p := range patterns {
		mux.HandleFunc(p, func(http.ResponseWriter, *http.Request) {})
	}
	reached := map[string]bool{}
	for _, probe := range routerWalkProbes {
		_, p := mux.Handler(httptest.NewRequest(probe.method, probe.path, http.NoBody))
		reached[p] = true
	}
	for _, p := range patterns {
		_, outside := outsideAPIRoutes[p]
		assert.True(t, outside || reached[p], "route %q is registered and has no probe in routerWalkProbes", p)
	}
	for p := range outsideAPIRoutes {
		assert.Contains(t, patterns, p, "outsideAPIRoutes names a pattern nothing registers")
	}
}

// TestRouterWalk_EveryEntitySubRouteHasAProbe does the same for the routes
// below /api/v1/{plural}, which handleV1DynamicRoutes and the channel parser
// dispatch. Each fixed path segment those functions compare with must be a
// segment of a probe of a dynamic route.
func TestRouterWalk_EveryEntitySubRouteHasAProbe(t *testing.T) {
	probed := map[string]bool{}
	for _, probe := range routerWalkProbes {
		if strings.HasPrefix(probe.route, "/api/v1/{plural}/") {
			for seg := range strings.SplitSeq(probe.route, "/") {
				probed[seg] = true
			}
		}
	}
	src := parseRouteSource(t, ".")
	for _, fn := range []string{"handleV1DynamicRoutes", "splitChannelRoute", "parseChannelRoute"} {
		segments := src.comparedStrings(t, fn)
		require.NotEmpty(t, segments, "%s compares no segment; the dispatcher changed shape", fn)
		for _, seg := range segments {
			assert.True(t, probed[seg], "%s routes %q, which no probe in routerWalkProbes has", fn, seg)
		}
	}
}

// registeredPatterns returns every pattern this package and the web UI
// register: those in the source of both, and those of the route list the UI
// host gets, which is registered in a loop.
func registeredPatterns(t *testing.T) []string {
	t.Helper()
	found := map[string]bool{}
	for _, dir := range []string{".", filepath.Join("..", "dataentry")} {
		src := parseRouteSource(t, dir)
		patterns := src.muxPatterns(t)
		require.NotEmpty(t, patterns, "%s registers no route; the registration changed shape", dir)
		for _, p := range patterns {
			found[p] = true
		}
	}
	for _, r := range newUIHost(newHandlerTestApp(t)).Routes {
		found[r.Pattern] = true
	}
	return slices.Sorted(maps.Keys(found))
}

// routeSource is the non-test source of one package, with its constants.
type routeSource struct {
	fset   *token.FileSet
	files  []*ast.File
	consts map[string]ast.Expr
}

func parseRouteSource(t *testing.T, dir string) routeSource {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	require.NoError(t, err)
	src := routeSource{fset: token.NewFileSet(), consts: map[string]ast.Expr{}}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(src.fset, name, nil, parser.SkipObjectResolution)
		require.NoError(t, err)
		src.files = append(src.files, file)
		for _, decl := range file.Decls {
			src.addConsts(decl)
		}
	}
	return src
}

func (s routeSource) addConsts(decl ast.Decl) {
	gen, ok := decl.(*ast.GenDecl)
	if !ok || gen.Tok != token.CONST {
		return
	}
	for _, spec := range gen.Specs {
		v, ok := spec.(*ast.ValueSpec)
		if !ok || len(v.Values) != len(v.Names) {
			continue
		}
		for i, name := range v.Names {
			s.consts[name.Name] = v.Values[i]
		}
	}
}

// text returns the string value of a constant expression.
func (s routeSource) text(expr ast.Expr) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		return constant.StringVal(constant.MakeFromLiteral(e.Value, e.Kind, 0)), true
	case *ast.Ident:
		value, ok := s.consts[e.Name]
		if !ok {
			return "", false
		}
		return s.text(value)
	case *ast.BinaryExpr:
		left, okLeft := s.text(e.X)
		right, okRight := s.text(e.Y)
		return left + right, okLeft && okRight && e.Op == token.ADD
	}
	return "", false
}

// pattern returns the pattern a registration call passes. A trailing
// variable becomes a wildcard of its name. A `Pattern` field is an entry of
// the UI host's route list, which [registeredPatterns] reads itself.
func (s routeSource) pattern(expr ast.Expr) (pattern string, listed, ok bool) {
	if p, ok := s.text(expr); ok {
		return p, false, true
	}
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		return "", true, e.Sel.Name == "Pattern"
	case *ast.BinaryExpr:
		prefix, okPrefix := s.text(e.X)
		variable, okVar := e.Y.(*ast.Ident)
		if okPrefix && okVar {
			return prefix + "{" + variable.Name + "}", false, true
		}
	}
	return "", false, false
}

// muxPatterns returns the pattern of each `mux.Handle` and `mux.HandleFunc`
// call. A pattern it cannot read fails the test.
func (s routeSource) muxPatterns(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, file := range s.files {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
				return true
			}
			p, listed, ok := s.pattern(call.Args[0])
			require.True(t, ok, "%s: cannot read the route pattern; write it as a constant", s.fset.Position(call.Pos()))
			if !listed {
				out = append(out, p)
			}
			return true
		})
	}
	return out
}

// comparedStrings returns the constant strings the function name compares a
// value with, in a `case`, `==` or `!=`, except the empty string.
func (s routeSource) comparedStrings(t *testing.T, name string) []string {
	t.Helper()
	found := map[string]bool{}
	for _, file := range s.files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != name {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				for _, expr := range comparedExprs(n) {
					if text, ok := s.text(expr); ok && text != "" {
						found[text] = true
					}
				}
				return true
			})
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// comparedExprs returns the operands n compares.
func comparedExprs(n ast.Node) []ast.Expr {
	switch n := n.(type) {
	case *ast.CaseClause:
		return n.List
	case *ast.BinaryExpr:
		if n.Op == token.EQL || n.Op == token.NEQ {
			return []ast.Expr{n.X, n.Y}
		}
	}
	return nil
}
