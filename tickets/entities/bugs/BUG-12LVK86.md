---
id: BUG-12LVK86
type: bug
title: A filter on a list of numbers, dates or booleans reads the list as empty
description: filter.Match drops list elements that are not strings, so a clause on such a list compares with an empty list.
priority: medium
started: "2026-12-13"
status: in-progress
---

`filter.Match` keeps only the string elements of a list. A list property of type
`integer`, `decimal`, `boolean` or `date` that is stored with typed values, such
as `scores: [5]`, is therefore compared as an empty list.

- `when: ["scores=5"]` does not match `[5]`, but matches `["5"]`.
- A `relations:` constraint with `max: 0` and `where: ["scores=5"]` passes.

Copy guards refuse such a clause when the schema loads (BUG-CU0JBX4). Ordinary
validation rules still skip these entities without a message.

The reverse also happens: a property declared as one `integer` but stored as a
list, such as `count: [5000]`, does not match `count>1000` in the `where:` of a
`relations:` constraint. Nothing reports the entity.
