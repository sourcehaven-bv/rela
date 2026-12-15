---
id: RR-3YOQ1SW
type: review-response
title: FieldVisibleOnEveryRow treats every global role as applying to every row
finding: 'affordances/fieldfilter.go short-circuits on a global role''s visible: grant and assumes local roles add none once a global role reads the type. A row-scoped global role breaks both: list filters and sorts on a field another role hides get pushed down over rows where the row-scoped role does not apply, an oracle for the hidden value.'
severity: critical
resolution: FieldVisibleOnEveryRow treats a role with a conditional read as applying to some rows only. TestRowGrants_FieldVisibleOnEveryRow checks it against FieldVerdicts.
status: addressed
---
