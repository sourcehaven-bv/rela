---
id: RR-WI61K4S
type: review-response
title: Roll-up properties absent from the source the rules see
finding: A same-entity source is the raw row without per-reader roll-ups.
severity: minor
reason: 'No validation rule sees roll-ups: they are computed on the HTTP read path, and write-path validation reads the stored row too. Not specific to copy guards.'
status: wont-fix
---
