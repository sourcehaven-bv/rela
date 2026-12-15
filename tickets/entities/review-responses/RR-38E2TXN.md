---
id: RR-38E2TXN
type: review-response
title: The guide says a query condition is checked when the project loads
finding: The Queries section says rela checks the whole section at load. Only rela validate refuses a where or marks condition that does not compile; the server starts and the read answers 500 (issue 416).
severity: minor
resolution: The guide now says so for queries. It also corrects the same claim about list, board and action conditions.
status: addressed
---
