---
id: RR-3B3ZDD2
type: review-response
title: Shown value format changed
finding: --show-values quotes fmt.Sprint(v).
severity: nit
reason: Quoting makes the value boundary visible; only used when the operator opts in.
status: wont-fix
---
