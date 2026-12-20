package mcp

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// pqFault is the text of a backend fault that must never reach a client.
const pqFault = `pq: relation "tenant_42.entities" does not exist (SQLSTATE 42P01)`

func classifiedText(t *testing.T, err error) string {
	t.Helper()
	res := toolErrorResult(context.Background(), err)
	if !res.IsError {
		t.Fatalf("toolErrorResult(%v) is not an error result", err)
	}
	return resultText(t, res)
}

// TestToolErrorResult_HidesFaults pins BUG-M480G3G: an error that is not a
// client refusal, however it is wrapped, answers the fixed text only.
func TestToolErrorResult_HidesFaults(t *testing.T) {
	faults := map[string]error{
		"bare":            errors.New(pqFault),
		"wrapped":         fmt.Errorf("entitymanager: unique check for TKT-1: %w", errors.New(pqFault)),
		"search prefix":   fmt.Errorf("search failed: %w", errors.New(pqFault)),
		"hook failed":     fmt.Errorf("%w: %s", entitymanager.ErrHookFailed, pqFault),
		"comment wrapper": fmt.Errorf("comment operation failed: %w", errors.New(pqFault)),
	}
	for name, err := range faults {
		t.Run(name, func(t *testing.T) {
			if got := classifiedText(t, err); got != internalErrorText {
				t.Errorf("text = %q, want %q", got, internalErrorText)
			}
		})
	}
}

// TestToolErrorResult_RefusalsKeepText pins the other side: a refusal the
// caller can act on keeps its text.
func TestToolErrorResult_RefusalsKeepText(t *testing.T) {
	refusals := map[string]error{
		"argument":     refusef("required argument %q not found", "id"),
		"validation":   &entitymanager.ValidationError{Errors: []*metamodel.ValidationError{{Message: "title is required"}}},
		"unique":       store.UniquePropertyError{Property: "code"},
		"cardinality":  &entitymanager.CardinalityError{},
		"row op":       fmt.Errorf("%w: key %q is already in use", entitymanager.ErrRowOp, "r1"),
		"illegal move": fmt.Errorf("status: %w", transitions.ErrIllegalTransition),
		"exists":       fmt.Errorf("%w: TKT-1", entitymanager.ErrEntityAlreadyExists),
		"forbidden":    &acl.ForbiddenError{Decision: acl.Decision{Reason: "no update grant"}},
		"filter":       fmt.Errorf("%w: entity.x", errUnsupportedFilter),
	}
	for name, err := range refusals {
		t.Run(name, func(t *testing.T) {
			if got := classifiedText(t, err); got != err.Error() {
				t.Errorf("text = %q, want %q", got, err.Error())
			}
		})
	}
}

// TestNoErrorTextOutsideClientErrors is the MCP form of the data-entry
// guard of the same name (BUG-E3V44J, BUG-M480G3G). A tool result built
// from an error's text, as `x.Error()` or a fmt.Sprint* or fmt.Errorf over
// one, must go through [toolErrorResult], or sit in a function that matches
// typed client errors first. A [refusef] that wraps an error marks that
// error's text as safe, so it is held to the same list. Each function is
// listed with the reason its text is safe; a new one fails until reviewed.
func TestNoErrorTextOutsideClientErrors(t *testing.T) {
	allowed := map[string]string{
		"toolErrorResult":        "the classifier itself",
		"conversionErrorResult":  "*affordances.FieldWriteError only",
		"handleUpdateEntity":     "entitymanager.ErrRowOp only",
		"writeErrorResult":       "entitymanager.ErrConcurrentChange only",
		"handleCompleteFlowStep": "flowview.ErrConflict only",
		"luaScriptErrorResult":   "Lua tools are not registered on remote MCP (stdio only)",
		"handleLuaEval":          "Lua tools are not registered on remote MCP (stdio only)",
		"handleLuaRun":           "Lua tools are not registered on remote MCP (stdio only)",
		"filesArg":               "wraps fileInput, whose errors are all refusals",
		"fileItem":               "base64 decode of the request's own content",
		"handleAttachFile":       "base64 decode of the request's own content",
		"compileListFilter":      "predicate compile and traversal check of the request's filter",
	}
	sinks := map[string]bool{"errorResult": true, "textResult": true, "refusef": true}
	found := map[string]bool{}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				id, ok := call.Fun.(*ast.Ident)
				if !ok || !sinks[id.Name] || !passesErrorText(call.Args) {
					return true
				}
				found[fn.Name.Name] = true
				if _, ok := allowed[fn.Name.Name]; !ok {
					t.Errorf("%s: %s in %s carries an error's text; pass the error to toolErrorResult",
						fset.Position(call.Pos()), id.Name, fn.Name.Name)
				}
				return true
			})
		}
	}
	for name := range allowed {
		if !found[name] {
			t.Errorf("allowed function %s no longer builds a result from an error's text; remove it", name)
		}
	}
}

func passesErrorText(args []ast.Expr) bool {
	return slices.ContainsFunc(args, isErrorTextExpr)
}

// isErrorTextExpr reports whether expr is `x.Error()`, an identifier named
// like an error (err, or ending in Err or err), or a fmt.Sprint*,
// fmt.Errorf or string concatenation over one.
func isErrorTextExpr(expr ast.Expr) bool {
	switch v := expr.(type) {
	case *ast.Ident:
		return v.Name != "errorResult" && (strings.HasSuffix(v.Name, "err") || strings.HasSuffix(v.Name, "Err"))
	case *ast.ParenExpr:
		return isErrorTextExpr(v.X)
	case *ast.BinaryExpr:
		return isErrorTextExpr(v.X) || isErrorTextExpr(v.Y)
	case *ast.CallExpr:
		sel, ok := v.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if sel.Sel.Name == "Error" && len(v.Args) == 0 {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "fmt" &&
			(strings.HasPrefix(sel.Sel.Name, "Sprint") || sel.Sel.Name == "Errorf") {

			return slices.ContainsFunc(v.Args, isErrorTextExpr)
		}
	}
	return false
}
