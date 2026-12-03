---
id: RR-8SVHUHY
type: review-response
title: Conversion 403s lack rule_kind and rule_id
finding: conversions_handler wrote forbidden via writeV1Error without rule fields.
severity: minor
resolution: Uses writeForbiddenProblem and writeAffordanceDenialError.
status: addressed
---
