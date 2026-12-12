---
id: RR-PRJULH7
type: review-response
title: No tests for conflict, restore and CalDAV body checks
finding: The body check on merge-conflict resolve, history restore and CalDAV had no test.
severity: significant
resolution: Added TestV1ConflictResolve_BodyFieldGate, TestFacedHistory_RestoreRespectsBodyField and TestCalDAV_FieldsBlockGatesBody. Each fails with its check disabled.
status: addressed
---
