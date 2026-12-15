---
id: RR-BGJ5IR6
type: review-response
title: Classification audit and mapprincipal under-report
finding: cli/classification_acl.go uses ReadsEveryRow and aclmap/mapprincipal credits per type; a row-scoped reader is reported as reading nothing or as unconditional.
severity: minor
resolution: The reports judge a conditional role on the row, or name its condition per type (aclmap TypeAccess.Conditional). Classification audit uses the widest role.
status: addressed
---
