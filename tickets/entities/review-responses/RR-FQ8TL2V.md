---
id: RR-FQ8TL2V
type: review-response
title: A stale edit moved the to-do back
finding: A missing edge always counted as a join, so an edit from a client that last saw the to-do in a collection it had left moved it back through singleMemberships.
severity: significant
resolution: 'A missing membership with an alias only re-asserts the edge without removing others, as before. Only a PUT without an alias joins. Test: a stale edit does not move the to-do back.'
status: addressed
---
