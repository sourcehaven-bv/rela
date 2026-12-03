---
id: RR-R5BKGBD
type: review-response
title: sqlite inexact-key probe must cover group keys
finding: sqlite falls back to naive when a sort key holds a non-text JSON value. Group keys need the same probe or SQL and Go split groups differently.
severity: significant
resolution: 'Plan: the sqlite grouped read probes By keys with orderIsInexact and falls back to the naive grouping.'
status: addressed
---
