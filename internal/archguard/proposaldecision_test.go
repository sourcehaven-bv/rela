package archguard

import (
	"go/ast"
	"go/token"
	"slices"
	"testing"
)

// proposalDecisionGuard is the vocabulary of the proposal decision rule.
var proposalDecisionGuard = guard{
	what: "acl.DecideProposal, acl.AuthorizeProposal or acl.RelationWriteReach reference",
	list: "proposalDecisionAllowlist",
	advice: "these answer whether a principal may PROPOSE a write, with the client's write mode left " +
		"out. A path that writes must ask ACL.AuthorizeWrite, or a proposing client writes live",
}

// proposalDecisionAllowlist names the files that plan or describe a write and
// never perform one.
var proposalDecisionAllowlist = map[string]allowed{
	"internal/aclmap/capabilities.go": {1, "describes what a principal may do; writes nothing"},
	"internal/entitymanager/manager.go": {1, "authorizeAndAudit on the handle of Changesets.Plan, whose " +
		"store refuses writes"},
	"internal/httpapi/incoming_field.go": {1, "narrows a hint that ACL.AuthorizeWrite already allowed; " +
		"writes nothing"},
}

// proposalDecisionFuncs are the functions of package acl that leave the write
// mode out.
var proposalDecisionFuncs = []string{"DecideProposal", "AuthorizeProposal", "RelationWriteReach"}

func proposalDecisions(fset *token.FileSet, file *ast.File) []token.Position {
	var found []token.Position
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if ok && slices.Contains(proposalDecisionFuncs, sel.Sel.Name) {
			found = append(found, fset.Position(sel.Sel.Pos()))
		}
		return true
	})
	return found
}

// TestProposalDecisionCallers pins who may ask the ACL without the write mode.
func TestProposalDecisionCallers(t *testing.T) {
	t.Parallel()
	checkReasons(t, proposalDecisionAllowlist)
	checkAllowlist(t, proposalDecisionGuard,
		scanTree(t, repoRoot, scannedRoots, proposalDecisions), proposalDecisionAllowlist)
}
