---
id: RR-72YMWOF
type: review-response
title: N lineage queries per delete
finding: One query per incident relation.
severity: nit
reason: Runs before the Tx so holds no lock; matches the existing lineageIDs pattern.
status: wont-fix
---
