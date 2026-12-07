---
id: RR-PPA6K03
type: review-response
title: Weak migration tests
finding: Conflict cases never ran Apply and KeepsComments ignored detection.
severity: nit
resolution: Helper always applies and asserts byte-identical output for skipped cases; detection checked; coverage-only assert dropped.
status: addressed
---
