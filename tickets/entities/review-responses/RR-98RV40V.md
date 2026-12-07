---
id: RR-98RV40V
type: review-response
title: SQLite JSON path breaks on a quote in a field name
finding: The path $."field" is invalid if a record field name contains a double quote.
severity: minor
reason: The name is a bound parameter, so the worst case is a failed query, not injection; record field names are operator-chosen identifiers in schema.yaml.
status: wont-fix
---
