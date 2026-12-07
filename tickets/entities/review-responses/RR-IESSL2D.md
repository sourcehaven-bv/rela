---
id: RR-IESSL2D
type: review-response
title: Sum and relation keys read every row
finding: sum/avg/min/max and group_by over a relation take the whole-set path; the review suggested SQL SUM in the grouped read and a Related join for the relation key.
severity: significant
resolution: 'Filed as allowlisted request-path debt, the fix the review offered: the scanType entry''s reason now names grouped reads with a relation key or a non-count summary, under TKT-5SXPBL1. SQL aggregates are left there because exact decimal sums, date min/max, roll-ups and per-row folding of hidden values do not map onto one SQL expression per backend.'
status: addressed
---
