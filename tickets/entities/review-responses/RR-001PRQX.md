---
id: RR-001PRQX
type: review-response
title: The guide's Lua example ignores a failed read
finding: rela.get_entity returns nil on any error, and the example skipped nil.
severity: minor
resolution: The example reports nil as a problem, and the guide says why.
status: addressed
---
