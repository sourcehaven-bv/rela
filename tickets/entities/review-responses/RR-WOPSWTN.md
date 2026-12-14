---
id: RR-WOPSWTN
type: review-response
title: Id generation in a store transaction may wait for a second connection
finding: Batch and linked creates generate ids while they hold the write lock. Reading the reserved number through the pool can then stall every writer.
severity: significant
resolution: Nothing is wired yet. The requirement is in the ReservedIDs comment and on TKT-45J3MAF, which wires it.
status: addressed
---
