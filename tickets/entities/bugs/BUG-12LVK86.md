---
id: BUG-12LVK86
type: bug
title: A filter on a list of numbers, dates or booleans reads the list as empty
description: filter.Match drops list elements that are not strings, so a clause on such a list compares with an empty list.
priority: medium
why1: filter.Match kept only the string elements of a list, so [5] became an empty list.
why2: The list branch was written for multi-select text and compared every element as a string.
why3: Typed lists came later, and a clause on one falls back to this matcher without a test of that path.
why4: An empty result reads as an ordinary non-match, so nothing showed that the clause was never judged.
why5: The matcher had tests per scalar type, but list tests for text and decimals only.
prevention: TestMatchList_ElementTypes runs every element type, typed and as text. TestRelationConstraint_WhereOnTypedValues pins the effect on min and max.
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

`filter.Match` keeps only the string elements of a list. A list property of type
`integer`, `decimal`, `boolean` or `date` that is stored with typed values, such
as `scores: [5]`, is therefore compared as an empty list.

- `when: ["scores=5"]` does not match `[5]`, but matches `["5"]`.
- A `relations:` constraint with `max: 0` and `where: ["scores=5"]` passes.

Until this fix, copy guards refused such a clause when the schema loaded
(BUG-CU0JBX4), and ordinary rules skipped these entities without a message.

The reverse also happens: a property declared as one `integer` but stored as a
list, such as `count: [5000]`, does not match `count>1000` in the `where:` of a
`relations:` constraint. Nothing reports the entity.
