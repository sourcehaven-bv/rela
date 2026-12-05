---
id: RR-WP6UFLM
type: review-response
title: Match invalid_row_op by full problem type
finding: The 422 handler must match the problem type URI https://rela.dev/errors/invalid_row_op, not the status alone, so other 422s keep the validation error path.
severity: nit
resolution: Plan matches problem.type ending in /invalid_row_op.
status: addressed
---
