---
id: BUG-A28WK3T
type: bug
title: A filter clause on a list of strings fails to compile
description: AndFilters wraps a single contains() call in parentheses, which the predicate compiler refuses.
priority: medium
started: "2026-12-13"
status: in-progress
---

`when: ["tags=red"]` on a `string` property with `list: true` stops the schema
from loading:

validation "x": when: "tags=red" on "a": predicate: compile error at line 1:
multi-value return adjustment is not allowed

`predicatefns.AndFilters` puts parentheses around the single `contains(...)`
call, which the compiler refuses.
