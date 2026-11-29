---
id: RR-SGEKY6T
type: review-response
title: Nested-cell check is a denylist
finding: Only a few list and map types were refused, so []map[string]any or a struct cell slipped past the hard rule.
severity: minor
resolution: isScalarCell is an allowlist of bool, string, number and time.Time. Test with a typed nested cell.
status: addressed
---
