---
id: RR-GOLZMVL
type: review-response
title: Index use under generic plans unproven
finding: Property names are bind parameters; a cached generic plan cannot match the index expression.
severity: significant
reason: The bound property name affects every existing list index and order key, not only date ranges, so it needs its own change. Filed as TKT-YQO6XOC with an EXPLAIN under force_generic_plan as acceptance.
status: deferred
---
