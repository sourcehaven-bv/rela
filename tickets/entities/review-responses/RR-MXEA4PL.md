---
id: RR-MXEA4PL
type: review-response
title: Retain terminal escaping in reference JSON
finding: Switching to generic config output dropped terminal escaping
severity: significant
resolution: Use writeJSONLine for all reports and test bidi controls.
status: addressed
---
