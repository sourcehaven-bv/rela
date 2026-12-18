---
id: RR-KMUIBWY
type: review-response
title: 'Code: Class is a serve-time field on the config struct'
finding: ListGroup.Class is filled only when serving; other users of the type always see it empty.
severity: significant
reason: Same shape as KanbanCellColor.Class (yaml:"-" and json omitempty) which the SPA already reads; a separate wire type for one field would duplicate ListGroupBy in apiwire. Never read from YAML (TestListGroup_ClassNotReadFromYAML).
status: wont-fix
---
