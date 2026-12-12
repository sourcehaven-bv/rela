---
id: RR-45G3VCW
type: review-response
title: Exempt clauses pass load but the legacy matcher rejects them
finding: count~fo*, enum fuzzy-with-wildcard and rows clauses passed load as not transpilable and failed on every entity at runtime.
severity: significant
resolution: An exempt clause must pass filter.CheckClause, the legacy matcher's own operator and rows check. Tests for integer fuzzy and rows.
status: addressed
---
