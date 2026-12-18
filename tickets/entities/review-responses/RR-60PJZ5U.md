---
id: RR-60PJZ5U
type: review-response
title: Instruction and memory budgets are not enforceable
finding: gopher-lua has no instruction hook, per-state memory limits are documented as impossible, math.random and print are open, and pairs is already insertion-ordered.
severity: significant
resolution: 'Addressed in the design: wall timeout plus proxy caps on nodes, string size and depth, process memory limit, no random or print; the timeout''s effect on replica agreement is documented. Phase 2 scope.'
status: addressed
---
