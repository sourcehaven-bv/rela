---
id: RR-3OF8JO6
type: review-response
title: Confirm property_not_visible is policy-only
finding: A filter refusal that depends on rows would let a hidden write flip 200 and 400.
severity: minor
resolution: FieldVisibleOnEveryRow takes ctx and type and property only. TestLiveGantt_GatesBeforeFold subscribes a filtered gantt and asserts hidden writes send no frame.
status: addressed
---
