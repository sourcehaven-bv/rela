---
id: RR-XW3CWZL
type: review-response
title: 'Code review: a permission is judged after the selection removes the role'
finding: A selection that approves a ticket and removes the relation that gives the approver that permission failed or passed depending on the order of evaluation.
severity: significant
resolution: 'judgedGuard answers from the state before the apply and keeps the answer for the whole apply. A when: condition still sees the selection. Tested in TestChangesetApply_Guard, also for the trigger of a created row.'
status: addressed
---
