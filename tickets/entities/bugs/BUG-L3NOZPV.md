---
id: BUG-L3NOZPV
type: bug
title: List row tokens resolve field verdicts per row
description: 'Row tokens on the list path resolve field verdicts once per row, which is a lookup per row when a visible: when: uses related().'
priority: medium
status: backlog
---

Since #214 the list handler calls `aff.hiddenProperties` once per row to omit
tokens for redacted properties. With a `visible:` `when:` that uses
`related(...)`, that is a lookup per row, against
`.agents/rules/collection-reads.md`. Take the verdicts from the per-page priming
that `primeRowFields` already does, and pin the cost with a budget test. Found
in the TKT-JOD7Y24 code review.
