package aclaudit

import "fmt"

// ProposingTask is a scheduled task in proposal mode. External says that it
// may still act outside rela, through http, mail or ai.
type ProposingTask struct {
	Name     string
	External bool
}

// CheckProposingTasks reports (A18) the scheduled tasks that propose their
// writes. Proposal mode holds back changes to rela, not what a script sends
// elsewhere, so the finding names the tasks whose traffic a reviewer of
// changesets does not see. The caller supplies the tasks.
func CheckProposingTasks(tasks []ProposingTask) []Finding {
	f := make([]Finding, 0, len(tasks))
	for _, task := range tasks {
		detail := fmt.Sprintf("scheduled task %q proposes its writes to rela", task.Name)
		if task.External {
			detail += "; its http, mail or ai capability still acts at once and no reviewer sees it"
		}
		f = append(f, Finding{Rule: "A18-proposing-task", Severity: Info, Subject: task.Name, Detail: detail})
	}
	return f
}
