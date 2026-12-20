---
id: RR-S8AV7TQ
type: review-response
title: Guarded cross-entity copies skipped the field gate
finding: The first version skipped the check for any guarded copy, but only a guarded face-to-face copy of the same entity lets its guard stand in for the write check.
severity: significant
resolution: The skip now keys on plan.guardAuthorizes; TestCopy_GuardedCrossEntityCopyPassesTheFieldGate covers it.
status: addressed
---
