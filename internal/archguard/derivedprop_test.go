package archguard

import (
	"go/ast"
	"go/token"
	"testing"
)

// derivedPropGuard is the vocabulary of the derived property rule.
var derivedPropGuard = guard{
	what: "comparison of a property's Computed with the empty string",
	list: "derivedPropAllowlist",
	advice: "a computed property is one of three kinds that no caller may write; ask " +
		"PropertyDef.IsDerived, which also covers roll-ups and sequences",
}

// derivedPropAllowlist names the files that ask about computed alone.
var derivedPropAllowlist = map[string]allowed{
	"internal/computed/computed.go":              {1, "compiles the computed expressions"},
	"internal/dataentryconfig/editable_table.go": {1, "a refusal with its own message; the sequence case is beside it"},
	"internal/dataentryconfig/llmaction.go":      {1, "a refusal with its own message; the sequence case is beside it"},
	"internal/datamigration/generate.go":         {1, "drafts the recompute step"},
	"internal/datamigration/steps.go":            {1, "checks the recompute step"},
	"internal/entitymanager/computed.go":         {1, "rejectComputedChanges, which pins a sequence first"},
	"internal/flowcfg/triggers/schemacheck.go":   {1, "a refusal with its own message; the sequence case is beside it"},
	"internal/mcp/tools_schema.go":               {1, "the wire flag; the sequence flag is beside it"},
	"internal/metamodel/conversions.go":          {1, "a refusal with its own message; the sequence case is beside it"},
	"internal/metamodel/externalref.go":          {1, "options an external ref cannot have; it is not a string, so never a sequence"},
	"internal/metamodel/loader.go":               {1, "validates the computed expression"},
	"internal/metamodel/rollup.go":               {1, "options a roll-up cannot have; the sequence check refuses the pair"},
	"internal/metamodel/sequence.go":             {2, "IsDerived itself, and the options a sequence cannot have"},
	"internal/metamodel/shapecompare.go":         {1, "reports an added computed property"},
	"internal/realtimecfg/outputs.go":            {1, "a refusal with its own message; the sequence case is beside it"},
	"internal/realtimecfg/validate.go":           {1, "a refusal with its own message; the sequence case is beside it"},
	"internal/rollup/along.go":                   {2, "reads stored properties, and a sequence is stored"},
	"internal/rollup/rollup.go":                  {1, "reads stored properties, and a sequence is stored"},
	"internal/rollup/siblings.go":                {1, "reads stored properties, and a sequence is stored"},
	"internal/syncmerge/syncmerge.go":            {1, "a refusal with its own message; the sequence case is beside it"},
}

func computedComparisons(fset *token.FileSet, file *ast.File) []token.Position {
	var found []token.Position
	ast.Inspect(file, func(n ast.Node) bool {
		cmp, ok := n.(*ast.BinaryExpr)
		if !ok || (cmp.Op != token.EQL && cmp.Op != token.NEQ) {
			return true
		}
		sel, isSel := cmp.X.(*ast.SelectorExpr)
		lit, isLit := cmp.Y.(*ast.BasicLit)
		if isSel && isLit && sel.Sel.Name == "Computed" && lit.Value == `""` {
			found = append(found, fset.Position(sel.Sel.Pos()))
		}
		return true
	})
	return found
}

// TestDerivedPropertyChecks pins who may ask about a computed property
// without also asking about a sequence (TKT-YGCBXGR).
func TestDerivedPropertyChecks(t *testing.T) {
	t.Parallel()
	checkReasons(t, derivedPropAllowlist)
	checkAllowlist(t, derivedPropGuard,
		scanTree(t, repoRoot, scannedRoots, computedComparisons), derivedPropAllowlist)
}
