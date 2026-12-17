---
id: RR-9S1BTB2
type: review-response
title: Some authorization ran after the save hooks
finding: Row refs, transition guards and scope clears were checked after hooks had run.
severity: significant
resolution: 'Design: they run before any hook, and again on the final values.'
status: addressed
---
