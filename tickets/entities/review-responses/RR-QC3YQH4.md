---
id: RR-QC3YQH4
type: review-response
title: CLI -P can only send a string
finding: -P stores a raw string and splits on commas.
severity: significant
resolution: 'Built: the CLI -P flag has no rows parser, and a text value on a rows property fails the hard structure check. JSON input is a follow-up.'
status: addressed
---
