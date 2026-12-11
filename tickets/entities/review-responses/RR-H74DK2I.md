---
id: RR-H74DK2I
type: review-response
title: Collapsing to one type drops create_forms
finding: When entity_types expands to one type, create_forms entries for other types, or a create_form beside them, were dropped silently.
severity: minor
resolution: normalizeListTypes reports both cases as config errors. New case in TestValidateConfig_MultiTypeListErrors.
status: addressed
---
