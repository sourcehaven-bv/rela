---
id: RR-JGCX2ME
type: review-response
title: List commands and attach_render reach an empty entity_type
finding: 'A context: list command with a multi-type list_id and Lua attach_render on a multi-type list passed an empty type, giving a 500 or adopting the wrong list.'
severity: minor
resolution: Both refuse a multi-type list with a clear 400 or script error.
status: addressed
---
