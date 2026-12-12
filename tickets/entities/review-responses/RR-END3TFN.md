---
id: RR-END3TFN
type: review-response
title: 'Design: via without property must end on the person type'
finding: Otherwise non-person ids become pile owners and fail at runtime.
severity: minor
resolution: Wiring-time check against user_entity_type and a type filter in the header query.
status: addressed
---
