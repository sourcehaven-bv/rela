---
id: RR-IJQ6L82
type: review-response
title: Count by field streams every record into Go
finding: With By set the native aggregate gave up its GROUP BY and streamed every decoded document.
severity: significant
resolution: A count by a field is a GROUP BY through a per-database FieldKey expression; the conformance pins native against generic on sqlite and postgres.
status: addressed
---
