---
id: RR-6LHL49I
type: review-response
title: 'Code review: warnings of automations on a create are dropped'
finding: The outcome held the warnings from before the automations set their values.
severity: significant
resolution: The warnings are computed again after the automations. The outcome has a separate list for warnings of the automations themselves. Tested in TestApply_ReportsAutomationWarnings.
status: addressed
---
