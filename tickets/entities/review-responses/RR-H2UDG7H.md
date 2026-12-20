---
id: RR-H2UDG7H
type: review-response
title: AST guard covered only 422 selectors
finding: The guard missed other 4xx statuses, literal status ints and fmt.Sprint-style error text, which is how the relation routes slipped through.
severity: minor
resolution: The guard now covers every status of 400 and up, literal ints and fmt formatting of an error, with the allowlist kept.
status: addressed
---
