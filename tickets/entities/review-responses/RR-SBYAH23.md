---
id: RR-SBYAH23
type: review-response
title: Failed batch count re-queries per row
finding: A store outage gave N live queries and N warnings per page.
severity: minor
resolution: prime.go keeps the batch error per ref; TestPrimedCountsErrorIsKept.
status: addressed
---

**Finding:** A store outage gave N live queries and N warnings per page.
