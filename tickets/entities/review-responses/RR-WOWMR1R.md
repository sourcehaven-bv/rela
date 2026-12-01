---
id: RR-WOWMR1R
type: review-response
title: Grid fails with more than 100 owners
finding: Per-owner mode sent every owner of the list to _batch, which refuses more than 100.
severity: significant
resolution: The grid pages owners 100 at a time; GridView test covers 150 owners.
status: addressed
---
