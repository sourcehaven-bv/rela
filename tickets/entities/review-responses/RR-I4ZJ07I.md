---
id: RR-I4ZJ07I
type: review-response
title: Audit Prune is one unbounded transaction
finding: Prune hash-checks and deletes all rows before the cutoff under the chain lock; a multi-year first run blocks every audited write.
severity: significant
resolution: Prune gets a seq cap and the job loops; verify passes after a capped multi-call prune.
status: addressed
---
