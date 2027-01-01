package proposer_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"maps"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/testutil/logtest"
)

// refusalErrors are the exported errors of the entity manager that refuse a
// proposed change.
var refusalErrors = map[string]error{
	"AnchorBlockedError":       &entitymanager.AnchorBlockedError{},
	"CardinalityError":         &entitymanager.CardinalityError{},
	"ComputedWriteError":       &entitymanager.ComputedWriteError{},
	"FileWriteError":           &entitymanager.FileWriteError{},
	"PlanRefusedError":         &entitymanager.PlanRefusedError{},
	"ValidationError":          &entitymanager.ValidationError{},
	"ErrCardinalityExceeded":   entity.ErrCardinalityExceeded,
	"ErrCustomIDNotAllowed":    entitymanager.ErrCustomIDNotAllowed,
	"ErrHasRelations":          entity.ErrHasRelations,
	"ErrOwningRule":            entitymanager.ErrOwningRule,
	"ErrRelationAlreadyExists": entity.ErrRelationAlreadyExists,
	"ErrRelationTriggerCheck":  entitymanager.ErrRelationTriggerCheck,
	"ErrTriggerDepthExceeded":  entitymanager.ErrTriggerDepthExceeded,
	"ErrEntityAlreadyExists":   entitymanager.ErrEntityAlreadyExists,
	"ErrEntityNotFound":        entitymanager.ErrEntityNotFound,
	"ErrFaceImmutable":         entitymanager.ErrFaceImmutable,
	"ErrFaceNotDeclared":       entitymanager.ErrFaceNotDeclared,
	"ErrFaceRequired":          entitymanager.ErrFaceRequired,
	"ErrInvalidID":             entitymanager.ErrInvalidID,
	"ErrInvalidOrderPosition":  entitymanager.ErrInvalidOrderPosition,
	"ErrOrderRefNotSibling":    entitymanager.ErrOrderRefNotSibling,
	"ErrRelationFaceRequired":  entitymanager.ErrRelationFaceRequired,
	"ErrRelationNotFound":      entitymanager.ErrRelationNotFound,
	"ErrRelationNotOrderable":  entitymanager.ErrRelationNotOrderable,
	"ErrRowOp":                 entitymanager.ErrRowOp,
	"ErrTypeImmutable":         entitymanager.ErrTypeImmutable,
}

// otherErrors are the exported errors that no plan returns by themselves.
var otherErrors = map[string]string{
	"InvalidRelationError":         "wraps the refusal it is about",
	"JoinedRelationError":          "wraps the refusal it is about",
	"KeptEntityError":              "wraps the refusal it is about",
	"RelationCreateError":          "wraps the refusal it is about",
	"OpError":                      "wraps the refusal it is about",
	"ApplyError":                   "only an apply returns it",
	"ChangeConflictError":          "only an apply returns it",
	"ClearsError":                  "only an apply returns it",
	"ResolutionError":              "only a reviewer's resolution returns it",
	"BatchOpError":                 "no batch is planned",
	"ErrBatchInvalid":              "no batch is planned",
	"BatchKeptError":               "no batch is planned",
	"ErrUnknownConversion":         "no conversion is planned",
	"ErrConversionSourceMismatch":  "no conversion is planned",
	"ErrConversionInvalid":         "no conversion is planned",
	"ErrConversionFaceFamily":      "no conversion is planned",
	"ErrConversionSourceChanged":   "no conversion is planned",
	"ErrUnknownTaskItemConversion": "no conversion is planned",
	"ErrTaskItemInvalid":           "no conversion is planned",
	"ErrTaskItemSourceChanged":     "no conversion is planned",
	"ErrUnknownCopy":               "no copy is planned",
	"ErrCopySourceMissing":         "no copy is planned",
	"ErrProjection":                "no copy is planned",
	"ErrSnapshotConflict":          "no copy is planned",
	"ErrCopyFileReference":         "no copy is planned",
	"ErrCopyTargetRequired":        "no copy is planned",
	"ErrCopyTargetNotAllowed":      "no copy is planned",
	"ErrCopyTargetTypeMismatch":    "no copy is planned",
	"CopyCheckError":               "no copy is planned",
	"ErrRenameNotSupported":        "no rename is planned",
	"ErrRenameBlocked":             "no rename is planned",
	"ErrConcurrentChange":          "a retry can succeed",
	"ErrHookFailed":                "a failure of a script, not a refusal",
	"ErrSoftDeleteUnsupported":     "no soft delete is planned",
	"ErrVersionTagsUnsupported":    "no version tag is planned",
}

// TestRefusals_Complete: every exported error of the entity manager is either
// recorded as a refusal, or listed with the reason why not. It is not parallel,
// because it replaces the default logger.
func TestRefusals_Complete(t *testing.T) {
	names := exportedErrors(t, "../entitymanager")
	require.NotEmpty(t, names)
	for _, name := range names {
		_, refuses := refusalErrors[name]
		_, other := otherErrors[name]
		assert.NotEqual(t, refuses, other, "%s must be in exactly one of refusalErrors and otherErrors", name)
	}
	for name := range otherErrors {
		assert.Contains(t, names, name)
	}
	causes := maps.Clone(refusalErrors)
	causes["guard of a transition"] = transitions.ErrGuardDenied
	causes["conflict block"] = store.ErrConflictBlock
	causes["invalid text"] = &store.InvalidTextError{Where: `property "title"`, Problem: "contains NUL"}
	for name, cause := range causes {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			logged := logtest.Capture(t, slog.LevelWarn)
			f.deps.Planner = refusingPlanner{err: fmt.Errorf("plan: %w", cause)}
			w, err := proposer.New(f.deps)
			require.NoError(t, err)
			ctx, _, _ := f.open(t)
			_, err = w.PatchEntity(ctx, "T-1", setTitle("x"))
			require.Error(t, err)
			assert.Len(t, f.denied(), 1)
			assert.Empty(t, logged())
		})
	}
}

// exportedErrors returns the exported error variables and error types that the
// package in dir declares.
func exportedErrors(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	require.NoError(t, err)
	isError := regexp.MustCompile(`^(Err[A-Z]\w*|[A-Z]\w*Error)$`)
	var out []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, parseErr := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		require.NoError(t, parseErr)
		for _, decl := range parsed.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				for _, name := range declaredNames(spec) {
					if isError.MatchString(name) {
						out = append(out, name)
					}
				}
			}
		}
	}
	return out
}

func declaredNames(spec ast.Spec) []string {
	switch s := spec.(type) {
	case *ast.TypeSpec:
		return []string{s.Name.Name}
	case *ast.ValueSpec:
		out := make([]string, len(s.Names))
		for i, name := range s.Names {
			out[i] = name.Name
		}
		return out
	}
	return nil
}
