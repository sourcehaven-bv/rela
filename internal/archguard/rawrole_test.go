package archguard

import (
	"go/ast"
	"go/token"
	"testing"
)

// rawRoleGuard is the failure vocabulary of the rule that a role's `when:`
// conditions are not skipped (TKT-3X3P163).
var rawRoleGuard = guard{
	what: "role question that ignores the `when:` of a grant",
	list: "rawRoleAllowlist",
	advice: "a role may read or write only some rows of a type. Decide about a stored row with " +
		"acl.RolesOnRow or acl.RolesForSubject, and about a create with acl.RolesOnNewRow. If the " +
		"question really is about the type or the declared role, add the file to rawRoleAllowlist " +
		"with the reason",
}

// rawRoleCalls returns the position of every reference to an acl method that
// answers for a role without looking at a row: Request.ForEntity,
// Request.RoleGrantsVerbOnFace and RoleDef.Widest. ForEntity is matched by
// its three arguments, because the audit log has a method of the same name.
func rawRoleCalls(fset *token.FileSet, file *ast.File) []token.Position {
	var found []token.Position
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "ForEntity" && len(n.Args) == 3 {
				found = append(found, fset.Position(sel.Sel.Pos()))
			}
		case *ast.SelectorExpr:
			if n.Sel.Name == "RoleGrantsVerbOnFace" || n.Sel.Name == "Widest" {
				found = append(found, fset.Position(n.Sel.Pos()))
			}
		}
		return true
	})
	return found
}

// rawRoleAllowlist pins the callers outside internal/acl that ask about a
// role rather than about a row.
var rawRoleAllowlist = map[string]allowed{
	"internal/aclaudit/aclaudit.go":       {1, "report: can this role ever hold the grant"},
	"internal/aclaudit/rowgrants.go":      {1, "report: can this role ever write the condition's property"},
	"internal/aclmap/mapprincipal.go":     {2, "report: conditional grants are listed next to these with their condition"},
	"internal/affordances/fieldfilter.go": {1, "fails closed: only an unconditional read counts for a field shown on every row"},
	"internal/affordances/resolver.go":    {1, "has_role sees every role a user holds; field grants are filtered with acl.RolesOnRow"},
	"internal/affordances/searchscope.go": {1, "fails closed: conditional reads are compiled into the store query separately"},
	"internal/appbuild/triggeracl.go":     {2, "load check on an editor's type grants; a reader counts when a role can ever read"},
	"internal/cli/classification_acl.go":  {1, "report: who can ever read a type"},
	"internal/docssite/server.go":         {1, "static site: a role that reads some rows still has a section"},
	"internal/httpapi/listfieldgate.go":   {1, "load check: can a role ever read the type"},
	"internal/realtimecfg/validate.go":    {1, "load check: can a role ever read the type"},
}

// TestRawRoleCallers pins every caller outside internal/acl that asks about a
// role without a row.
func TestRawRoleCallers(t *testing.T) {
	t.Parallel()
	got := outsideACL(scanTree(t, repoRoot, scannedRoots, rawRoleCalls))
	if len(got) == 0 {
		t.Fatal("scanned no role questions at all; the walk is probably rooted wrong")
	}
	checkAllowlist(t, rawRoleGuard, got, rawRoleAllowlist)
}

func TestRawRoleAllowlist_HasReasons(t *testing.T) {
	t.Parallel()
	checkReasons(t, rawRoleAllowlist)
}
