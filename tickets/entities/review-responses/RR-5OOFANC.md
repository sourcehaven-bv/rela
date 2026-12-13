---
id: RR-5OOFANC
type: review-response
title: Historical subject lets not has_relation pass
finding: '[security] A historical subject returned zero edges, so a negated grant passed.'
severity: minor
resolution: Grants that count edges are denied before eval on a historical subject; errHistoricalCounts is the backstop; test row added.
status: addressed
---

**Finding:** [security] A historical subject returned zero edges, so a negated
grant passed.
