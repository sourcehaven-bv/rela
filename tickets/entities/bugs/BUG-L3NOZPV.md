---
id: BUG-L3NOZPV
type: bug
title: List row tokens resolve field verdicts per row
description: 'Row tokens on the list path resolve field verdicts once per row, which is a lookup per row when a visible: when: uses related().'
priority: medium
why1: The review saw hiddenProperties called per row and read it as a lookup per row
why2: The call runs on the page ctx that primeVerdicts primed, so its related() reads hit the per-page batch
why3: No test tied the row tokens to the list budget, so the cost was not visible from the code
why4: The priming happens in primeRowFields, away from the call, so a reader of the loop cannot see it
why5: Per-page cost is guarded by budget tests per path, and a new per-row call is only safe once a test covers it
prevention: The list budget test now asserts the token of a hidden field is omitted, pinning the token path to one traversal per page
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

Since #214 the list handler calls `aff.hiddenProperties` once per row to omit
tokens for redacted properties. With a `visible:` `when:` that uses
`related(...)`, that is a lookup per row, against
`.agents/rules/collection-reads.md`. Take the verdicts from the per-page priming
that `primeRowFields` already does, and pin the cost with a budget test. Found
in the TKT-JOD7Y24 code review.
