---
id: RR-7Y97ZE2
type: review-response
title: 'Code review: duplicated logic between the create and the apply'
finding: The apply repeated the follow-up of create automations and the audit of relation replacements.
severity: nit
resolution: Both use one shared function now (writeCreateAutomation, relationReplace.attribute).
status: addressed
---
