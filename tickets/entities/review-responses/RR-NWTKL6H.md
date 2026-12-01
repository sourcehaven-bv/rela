---
id: RR-NWTKL6H
type: review-response
title: Test source config mixed with data
finding: mapSource used a magic sanitize key; expandBody lacked a doc; SanitizeBody godoc duplicated the webhook reason.
severity: nit
resolution: Added sanitizingSource wrapper, doc comment, and moved the reason.
status: addressed
---
