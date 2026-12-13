package aclaudit

import "fmt"

// CheckProposingTasks reports (A18) scheduled tasks that propose their writes
// and may also use HTTP or mail. Proposal mode holds back changes to rela,
// not what the script sends elsewhere, so a reviewer of changesets does not
// see that traffic. The caller supplies the task names.
func CheckProposingTasks(tasks []string) []Finding {
	f := make([]Finding, 0, len(tasks))
	for _, name := range tasks {
		f = append(f, Finding{
			Rule: "A18-proposing-task-external", Severity: Info, Subject: name,
			Detail: fmt.Sprintf("scheduled task %q proposes its writes to rela, but its http or mail capability "+
				"still acts at once and no reviewer sees it", name),
		})
	}
	return f
}
