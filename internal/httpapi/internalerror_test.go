package httpapi

import (
	"bytes"
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/testutil/logtest"
)

// TestNoInternalErrorDetail is the guard for GitHub #1774: no 500 in this
// package may answer with an error's text. A store, file or database error
// can name paths, tables or rows the caller may not read, so the cause goes
// to the server log through [writeInternalError] instead.
//
// It looks at every call and composite literal that names
// http.StatusInternalServerError. Every other argument must be a literal, an
// http.* constant, or one of the few identifiers in safeIdents. A detail
// built from a variable fails, whatever the variable is called; the helpers
// themselves are exempt because their detail is the caller's, and their
// callers pass the error as a separate argument.
func TestNoInternalErrorDetail(t *testing.T) {
	exemptFuncs := map[string]bool{
		"writeInternalProblem":   true, // the one place a 500 detail is a parameter
		"writeInternalJSONError": true, // appends internalErrorDetail to a caller literal
	}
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
			if fn, ok := decl.(*ast.FuncDecl); ok && exemptFuncs[fn.Name.Name] {
				continue
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				var args []ast.Expr
				switch v := n.(type) {
				case *ast.CallExpr:
					args = v.Args
				case *ast.CompositeLit:
					args = v.Elts
				default:
					return true
				}
				if !names500(args) {
					return true
				}
				for _, arg := range args {
					if !safe500Arg(arg) {
						t.Errorf("%s: a 500 takes a non-literal argument; use writeInternalError",
							fset.Position(arg.Pos()))
					}
				}
				return true
			})
		}
	}
}

// TestNoErrorTextOutsideClientErrors extends [TestNoInternalErrorDetail]
// to every error status (BUG-E3V44J). A 4xx or 5xx call or literal whose
// arguments carry an error's text, as `x.Error()` or a fmt.Sprint* or
// fmt.Errorf of an error, must sit in a function that matches typed client
// errors first, so a store fault never reaches it. Each such function is
// listed with the reason its text is safe; a new one fails until it is
// reviewed and added.
func TestNoErrorTextOutsideClientErrors(t *testing.T) {
	allowed := map[string]string{
		"attachAsOf":                    "store.BindReadInstant judges only the requested instant",
		"decodeChannelJSON":             "JSON decode of the request body",
		"decodeLeaseBody":               "JSON decode of the request body",
		"decodeStrictBody":              "JSON decode of the request body",
		"handlePut":                     "JSON decode of the request body",
		"handleV1Action":                "request body read and decode",
		"handleV1Assign":                "JSON decode of the request body",
		"handleV1Conversions":           "JSON decode of the request body",
		"handleV1CreateEntity":          "JSON decode of the request body",
		"handleV1DryRunCreate":          "JSON decode of the request body",
		"handleV1UpdateEntity":          "JSON decode of the request body",
		"handleV1UpdateRelation":        "JSON decode of the request body",
		"handleV1ListOrder":             "JSON decode of the request body",
		"handleV1TaskItemConversions":   "JSON decode of the request body",
		"invoke":                        "JSON decode of the request body",
		"readMultipartUpload":           "multipart parse of the request body",
		"handle":                        "the typed webhook body-too-large error",
		"ganttFilterError":              "typed filter refusals that echo the caller's own key",
		"handleV1Gantt":                 "validation of the request's own filter parameters",
		"handleV1NextActionGet":         "parse of the request's surface parameter",
		"handleV1NextActionPost":        "errInvalidFeedback only",
		"handleV1Reconcile":             "planReconcile judges the request against the schema only",
		"runLLM":                        "*llmtask.ReplyError describes the AI reply, not a backend",
		"writeAmbiguousAddress":         "*visibility.AmbiguousAddressError only",
		"writeNamedQueryError":          "expandNamedQuery judges config and request parameters only",
		"writeRelationEditError":        "after isWriteRefusal",
		"writeRelationsApplyError":      "*store.InvalidTextError only",
		"writeRelationPosition":         "entitymanager.ErrInvalidOrderPosition only",
		"writeRestoreError":             "*entitymanager.ValidationError only",
		"writeSelectViewError":          "selectView judges config and the ?view parameter only",
		"handleV1CreateRelation":        "JSON decode, then isWriteRefusal",
		"handleV1ConflictResolve":       "JSON decode and conflict.ValidateResolved on the request body",
		"runLLMBatch":                   "llmtask.ErrBatchTooLarge and *llmtask.ReplyError only",
		"writeListPipelineError":        "typed list refusals: filter, search, page, group, view, scope and size limits",
		"writeCreateError":              "face sentinels only",
		"parseCreateOpts":               "entity.ParseFace on the request's face",
		"writePatchError":               "entitymanager.ErrRowOp only",
		"writeWriteRefused":             "after isWriteRefusal",
		"handleV1CloneEntity":           "*entitymanager.ValidationError only",
		"writeRestoreWriteError":        "face sentinels, then isWriteRefusal",
		"restoreRelationHistoryVersion": "entitymanager.ErrEntityNotFound, then isWriteRefusal",
		"writeAttachmentEntityError":    "after isWriteRefusal",
		"failPatch":                     "after isWriteRefusal",
		"writeCardinalityIfExceeded":    "*entitymanager.CardinalityError only",
		"writeCopyError":                "copy sentinels and *entitymanager.ValidationError",
		"writeEntityMakingError":        "conversion sentinels, cardinality and validation errors",
		"writeEntityMakingCreateError":  "after ClassifyCreateError rules out CreateErrUnknown",
		"writeBatchError":               "ClassifyCreateError classes other than CreateErrUnknown",
		"writeBatchInvalid":             "CreateErrInvalid errors only",
		"planEntity":                    "entity.ParseFace on the request's face",
		"writeFlowError":                "flowview sentinels only",
		"failWriteTarget":               "*visibility.AmbiguousAddressError only",
		"writeFaceRequired":             "*visibility.AmbiguousAddressError only",
		"refuseWorldIncapablePath":      "the errWorldUnsupported sentinel",
	}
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
				args := callOrLiteralArgs(n)
				if !namesErrorStatus(args) || !passesErrorText(args) {
					return true
				}
				found[fn.Name.Name] = true
				if _, ok := allowed[fn.Name.Name]; !ok {
					t.Errorf("%s: an error status in %s sends an error's text; match typed client errors "+
						"and send the rest to writeInternalError", fset.Position(n.Pos()), fn.Name.Name)
				}
				return true
			})
		}
	}
	for name := range allowed {
		if !found[name] {
			t.Errorf("allowed function %s no longer sends an error's text with an error status; remove it", name)
		}
	}
}

func callOrLiteralArgs(n ast.Node) []ast.Expr {
	switch v := n.(type) {
	case *ast.CallExpr:
		return v.Args
	case *ast.CompositeLit:
		return v.Elts
	}
	return nil
}

// nonErrorStatuses are the net/http status names below 400.
var nonErrorStatuses = map[string]bool{
	"StatusContinue": true, "StatusSwitchingProtocols": true, "StatusProcessing": true, "StatusEarlyHints": true,
	"StatusOK": true, "StatusCreated": true, "StatusAccepted": true, "StatusNonAuthoritativeInfo": true,
	"StatusNoContent": true, "StatusResetContent": true, "StatusPartialContent": true, "StatusMultiStatus": true,
	"StatusAlreadyReported": true, "StatusIMUsed": true, "StatusMultipleChoices": true,
	"StatusMovedPermanently": true, "StatusFound": true, "StatusSeeOther": true, "StatusNotModified": true,
	"StatusUseProxy": true, "StatusTemporaryRedirect": true, "StatusPermanentRedirect": true,
}

// namesErrorStatus reports whether args name a status of 400 or more, as an
// http.Status* constant or an integer literal.
func namesErrorStatus(args []ast.Expr) bool {
	for _, arg := range args {
		if kv, ok := arg.(*ast.KeyValueExpr); ok {
			arg = kv.Value
		}
		switch v := arg.(type) {
		case *ast.SelectorExpr:
			if x, ok := v.X.(*ast.Ident); ok && x.Name == "http" &&
				strings.HasPrefix(v.Sel.Name, "Status") && !nonErrorStatuses[v.Sel.Name] {

				return true
			}
		case *ast.BasicLit:
			if n, err := strconv.Atoi(v.Value); err == nil && v.Kind == token.INT && n >= 400 && n < 600 {
				return true
			}
		}
	}
	return false
}

func passesErrorText(args []ast.Expr) bool {
	for _, arg := range args {
		if kv, ok := arg.(*ast.KeyValueExpr); ok {
			arg = kv.Value
		}
		if isErrorTextExpr(arg) {
			return true
		}
	}
	return false
}

// isErrorTextExpr reports whether expr is `x.Error()`, or a fmt.Sprint*,
// fmt.Errorf or string concatenation over one, or a fmt call with an
// argument named like an error (err, or ending in Err or err).
func isErrorTextExpr(expr ast.Expr) bool {
	switch v := expr.(type) {
	case *ast.BinaryExpr:
		return isErrorTextExpr(v.X) || isErrorTextExpr(v.Y)
	case *ast.CallExpr:
		sel, ok := v.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if _, ok := sel.X.(*ast.Ident); ok && sel.Sel.Name == "Error" && len(v.Args) == 0 {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "fmt" &&
			(strings.HasPrefix(sel.Sel.Name, "Sprint") || sel.Sel.Name == "Errorf") {

			for _, a := range v.Args {
				if id, ok := a.(*ast.Ident); ok && (strings.HasSuffix(id.Name, "err") ||
					strings.HasSuffix(id.Name, "Err")) {

					return true
				}
				if isErrorTextExpr(a) {
					return true
				}
			}
		}
	}
	return false
}

// safeIdents are the identifiers a 500 call may pass: the response, the
// request, and the action correlation id, which the server generated.
var safeIdents = map[string]bool{
	"w": true, "r": true, "correlationID": true, "internalErrorDetail": true,
}

func names500(args []ast.Expr) bool {
	for _, arg := range args {
		if kv, ok := arg.(*ast.KeyValueExpr); ok {
			arg = kv.Value
		}
		if sel, ok := arg.(*ast.SelectorExpr); ok && sel.Sel.Name == "StatusInternalServerError" {
			return true
		}
	}
	return false
}

func safe500Arg(expr ast.Expr) bool {
	switch v := expr.(type) {
	case *ast.BasicLit:
		return true
	case *ast.Ident:
		return safeIdents[v.Name] || v.Name == "nil" || v.Name == "true" || v.Name == "false"
	case *ast.SelectorExpr:
		x, ok := v.X.(*ast.Ident)
		return ok && x.Name == "http"
	case *ast.KeyValueExpr:
		return safe500Arg(v.Value)
	case *ast.UnaryExpr:
		return safe500Arg(v.X)
	case *ast.CompositeLit:
		for _, elt := range v.Elts {
			if !safe500Arg(elt) {
				return false
			}
		}
		return true
	}
	return false
}

// TestWriteInternalError_HidesTheCause pins the helpers' contract: the
// client sees the code and title, the server log sees the cause, and a
// request the client abandoned gets neither.
func TestWriteInternalError_HidesTheCause(t *testing.T) {
	const secret = "pq: relation tenant_42.entities does not exist"
	for name, write := range map[string]func(http.ResponseWriter, *http.Request, error){
		"v1": func(w http.ResponseWriter, r *http.Request, err error) {
			writeInternalError(w, r, "read_failed", "Failed to read", err)
		},
		"json": func(w http.ResponseWriter, r *http.Request, err error) {
			writeInternalJSONError(w, r, "failed to save settings", err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			logtest.SetDefault(t, slog.NewTextHandler(&logs, nil))

			rec := httptest.NewRecorder()
			write(rec, httptest.NewRequest(http.MethodGet, "/api/v1/x", http.NoBody), errors.New(secret))
			if rec.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500", rec.Code)
			}
			body := rec.Body.String()
			if strings.Contains(body, "tenant_42") || !strings.Contains(body, internalErrorDetail) {
				t.Errorf("body = %s, want the generic detail and no cause", body)
			}
			if !strings.Contains(logs.String(), "tenant_42") {
				t.Errorf("log = %q, want the cause", logs.String())
			}

			// The client went away: the request context is canceled.
			logs.Reset()
			rec = httptest.NewRecorder()
			cctx, cancel := context.WithCancel(context.Background())
			cancel()
			write(rec, httptest.NewRequestWithContext(cctx, http.MethodGet, "/api/v1/x", http.NoBody),
				errors.Join(errors.New(secret), context.Canceled))
			if rec.Body.Len() != 0 || logs.Len() != 0 {
				t.Errorf("canceled request: body %q, log %q; want neither", rec.Body.String(), logs.String())
			}
		})
	}
}

// TestCloneEntity_UniqueCollisionIs422 pins that a clone failing validation
// is the client's problem, not the server's. A `unique:` property always
// collides with the source it was copied from, so the response must say so
// rather than hide it behind the generic 500.
func TestCloneEntity_UniqueCollisionIs422(t *testing.T) {
	meta := testMeta()
	ticket := meta.Entities["ticket"]
	props := maps.Clone(ticket.Properties)
	props["code"] = metamodel.PropertyDef{Type: "string", Unique: true}
	ticket.Properties = props
	meta.Entities["ticket"] = ticket

	f := newFixture()
	f.AddNode(&entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "One", "code": "A"}})
	app := newAppFromParts(nil, meta, f)

	rec := httptest.NewRecorder()
	app.write.handleV1CloneEntity(rec,
		httptest.NewRequest(http.MethodPost, "/api/v1/tickets/TKT-001/_actions/clone", http.NoBody),
		"ticket", "TKT-001")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "validation_failed") {
		t.Fatalf("clone = %d %s, want 422 validation_failed", rec.Code, rec.Body.String())
	}
}

// TestCloneEntity_LeavesOutTheSequenceNumber pins that a clone does not carry
// the number of its source, which is unique and which rela assigns.
func TestCloneEntity_LeavesOutTheSequenceNumber(t *testing.T) {
	meta := testMeta()
	ticket := meta.Entities["ticket"]
	props := maps.Clone(ticket.Properties)
	props["number"] = metamodel.PropertyDef{
		Type: "string", Unique: true, Sequence: &metamodel.SequenceDef{Format: "N-{number}"},
	}
	ticket.Properties = props
	meta.Entities["ticket"] = ticket

	f := newFixture()
	f.AddNode(&entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "One", "number": "N-1"}})
	app := newAppFromParts(nil, meta, f)

	rec := httptest.NewRecorder()
	app.write.handleV1CloneEntity(rec,
		httptest.NewRequest(http.MethodPost, "/api/v1/tickets/TKT-001/_actions/clone", http.NoBody),
		"ticket", "TKT-001")
	if rec.Code >= http.StatusBadRequest || !strings.Contains(rec.Body.String(), "N-2") {
		t.Fatalf("clone = %d %s, want a new entity with number N-2", rec.Code, rec.Body.String())
	}
}
