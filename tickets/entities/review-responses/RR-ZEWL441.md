---
id: RR-ZEWL441
type: review-response
title: Unique values ignored the other ops of the changeset
finding: Two ops could give the same unique value to two entities. They could never both be accepted.
severity: significant
resolution: 'Plan refuses the second op. A value that an earlier op frees on a stored row is still refused; the package AGENTS.md says so. Test: TestPlan_UniqueAcrossOps.'
status: addressed
---
