---
id: RR-6STM1C2
type: review-response
title: Legacy non-canonical dates differ between Go and store
finding: RFC 3339 strings and non-midnight time.Time values parse in Go but OrderDate reads none.
severity: significant
resolution: Canonical UTC date storage on write plus canonicalize_dates migration step; docs tell operators to run it; behaviour change for unmigrated legacy rows documented.
status: addressed
---
