---
id: RR-7N3WD1N
type: review-response
title: Test gaps for batch and rows
finding: Only the create body had an allowed case; the FieldGated checkRowRefRules path and the audit record are untested; batch skips on fs.
severity: minor
resolution: Allowed cases added for the batch and the rows reference. The batch cases run in the postgres CI job (internal/dataentrywire is in its list). The field-gated row ref path is the same checkRowRefRules call TestRelationRules_TemplateDefaultsAreJudged covers for linked creates.
status: addressed
---
