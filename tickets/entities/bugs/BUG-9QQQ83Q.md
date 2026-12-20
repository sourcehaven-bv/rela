---
id: BUG-9QQQ83Q
type: bug
title: List filter and sort gate uses the live field rule on as-of reads
priority: medium
status: backlog
---

## Description

Found in the design review of BUG-BINAR2. `gateListQuery`
(`internal/httpapi/listfieldgate.go`) judges a list `filter[]` or `sort` with
`FieldVisibleOnEveryRow` also on an `as_of` read. An as-of read redacts by the
historical rule (`FieldValueVisibleOnEveryRow`), where a role conferred through
`role_relations` no longer shows a field. So an as-of list read can filter or
sort on a field the reader does not see in the served past rows.

## Fix

Judge the gate with `FieldValueVisibleOnEveryRow` when
`affordances.IsHistoricalSubject(ctx)` holds, as `gateSearchQuery` does. Pin it
with an as-of list case for a role that sees the field only through
`role_relations`.
