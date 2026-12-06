---
id: RR-EA8B2OL
type: review-response
title: Write and Push both set for one field
finding: Today a field lands in at most one of Write or Push. A connector written against that may skip the push when it wrote. Rows can need both.
severity: minor
resolution: Documented on Result.Push and in the guide; the Lua test applies both.
status: addressed
---
