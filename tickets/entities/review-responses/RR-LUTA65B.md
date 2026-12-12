---
id: RR-LUTA65B
type: review-response
title: Write-enforced relation rules stay strict
finding: writerule.compileHop calls ResolveTraversal directly so an untyped union in a write-enforced rule stays refused at load with the existing type= message.
severity: minor
resolution: 'Kept on purpose: a write-enforced rule checks one hop target. The refusal is at load and names type=. Noted in the ExpandTraversal godoc.'
status: addressed
---

## Finding

writerule.compileHop calls ResolveTraversal directly, so an untyped union in a
write-enforced rule is still refused, with the existing 'add type=' message.
That is consistent (refused at load, not silently) but differs from validation
conditions.
