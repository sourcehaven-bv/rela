---
id: RR-1LQGRVD
type: review-response
title: Grouped search count runs the search twice over whole types
finding: searchGroups ran executeQueryCut a second time; a structured query loads whole types with bodies.
severity: significant
resolution: Structured queries over a property visible on every row count in the store, one counts-only grouped read per type; the Go path is bounded (relevance cap, 20,000 hits). Budget tests on memstore and scale-free on sqlite.
status: addressed
---
