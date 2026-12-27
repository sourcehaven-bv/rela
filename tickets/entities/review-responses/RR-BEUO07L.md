---
id: RR-BEUO07L
type: review-response
title: Two scans run while the write lock is held
finding: MarkedHolds reads all soft-deleted rows on each create, and Highest reads all rows of the type on the first create of a period.
severity: nit
reason: The unique check already lists the soft-deleted rows in the same transaction, and the second scan stops after the first successful create of a period. An index can follow when soft deletes grow.
status: wont-fix
---
