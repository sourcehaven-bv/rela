---
id: RR-Q13GDV9
type: review-response
title: The read gate guard misses a method passed as a value
finding: A caller that hands writeDelete to auditTx as a method value was not counted as asking the ACL.
severity: minor
resolution: The guard counts methods passed as arguments, with a planted case. runDeletion passes a closure.
status: addressed
---
