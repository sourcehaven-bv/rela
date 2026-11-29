---
id: RR-QGSDGTY
type: review-response
title: Reuse the record field validator
finding: validateRecordField already covers names/reserved/types; RowsDef is recursive.
severity: minor
resolution: 'Plan: call validateRecordField; refuse nested rows; cap fields at 50.'
status: addressed
---
