---
id: RR-19KGHZS
type: review-response
title: A stale alias made a join look like an edit
finding: An alias outlives a membership removed in rela, so the PUT counted as an edit and a refusal answered 2xx.
severity: minor
resolution: 'A missing membership with an alias is a stale edit, not a join: the membership is only re-asserted, without removing others, so the to-do is not moved back, and a refusal serves the stored to-do as before. A missing membership without an alias is a join. Test: a stale edit does not move the to-do back. Revised after code review.'
status: addressed
---
