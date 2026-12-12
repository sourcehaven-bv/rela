---
id: RR-EKPXPOJ
type: review-response
title: RunSpec.ReadOnly has no project guard in cmdexec
finding: '[security] cmdexec cannot tell project data from config\; a future caller could pass the root.'
severity: nit
resolution: RunSpec.ReadOnly godoc puts the duty on the caller and names transform.ResolveReadPaths\; the rule file says the same.
status: addressed
---
