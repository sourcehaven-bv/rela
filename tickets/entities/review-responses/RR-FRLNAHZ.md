---
id: RR-FRLNAHZ
type: review-response
title: Odd-shape differential only on memstore
finding: postgres and sqlite render OrderDate in SQL and were not covered.
severity: significant
resolution: assertDateRangeMatchesGoPath runs on memstore, sqlite and postgres with explicit expected ids per backend.
status: addressed
---
