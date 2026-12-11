---
id: RR-QSACG30
type: review-response
title: List id can collide with a per-type condition id
finding: A single-type list named a:b shares the condition key of multi-type list a for type b, which could fail open.
severity: minor
resolution: Config refuses a list id equal to another list's per-type condition id. New case in TestValidateConfig_MultiTypeListErrors.
status: addressed
---
