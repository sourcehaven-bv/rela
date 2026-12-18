---
id: BUG-A28WK3T
type: bug
title: A filter clause on a list of strings fails to compile
description: AndFilters wraps a single contains() call in parentheses, which the predicate compiler refuses.
priority: medium
why1: AndFilters put parentheses around a bare contains() call, which the predicate compiler refuses.
why2: The parentheses protect the one clause form that uses or, and were added to every clause.
why3: The list tests compiled the output of FromFilter, not of AndFilters, which is what the schema check runs.
why4: A clause that fails at load was taken for a schema mistake, so no one reported it.
why5: The parity test skipped the last step of the path that production uses.
prevention: TestCompileFilter_ListClauses compiles list clauses as production does and compares them with filter.Match.
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

`when: ["tags=red"]` on a `string` property with `list: true` stops the schema
from loading:

validation "x": when: "tags=red" on "a": predicate: compile error at line 1:
multi-value return adjustment is not allowed

`predicatefns.AndFilters` puts parentheses around the single `contains(...)`
call, which the compiler refuses.
