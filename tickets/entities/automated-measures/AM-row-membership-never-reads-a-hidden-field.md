---
id: AM-row-membership-never-reads-a-hidden-field
type: automated-measure
title: A list condition or next action that decides row membership evaluates the REDACTED entity, never raw store values
description: "A list condition: and a next action must evaluate the field-redacted candidate when a current_user predicate decides whether a row appears. A hidden property then binds Nil and every current-user form is false on Nil, so the pass is strictly narrower than an unredacted one. Pinned by TestNextAction_HiddenPropertyMakesCurrentUserConditionFalse (next actions) and TestViewCondition_HiddenPropertyMakesCurrentUserConditionFalse plus TestViewCondition_RedactionDoesNotWidenTheList (list condition:). Each verified to fail with the redaction removed. Query scopes are an accepted exception (BUG-8NEKDP, wont-fix): they evaluate stored values."
kind: test
location: internal/httpapi/nextaction_condition_test.go, internal/httpapi/viewcondition_redaction_test.go
status: active
---

Pins the IB-review finding on PR #1593 (RR-AEQBE5) for list `condition:` and
next actions.

**Accepted exception: query scopes.** `applyScope`
(`internal/httpapi/scopedread.go`) evaluates stored values, also for a scope
that names the reader. BUG-8NEKDP proposed to change that and is closed as
wont-fix: the read gate runs first, so a scope only narrows rows the reader may
already read, and `appbuild.QueryScopeVisibilityConflicts` warns the operator at
load. No test in this measure covers query scopes.

Field redaction strips a hidden property from the RESPONSE, so its value never
reaches the wire. That is not sufficient on its own. When a per-user predicate
decides **membership**, the surviving row set answers the predicate once per
row — so a reader recovers a hidden value one bit at a time without it ever
being serialized. The remedy is to evaluate the redacted candidate, which makes
the hidden property bind Nil.

**This is a rule about PER-USER predicates, not about redaction order in
general.** `AM-feed-field-redaction` pins the OPPOSITE order for the ICS feed
on purpose: there the `where:` clause is operator-authored and principal
independent, and redacting first would make feed membership vary per principal
— the same divergence, arriving from the other direction. The distinguishing
question is whether the predicate can name the reader:

- A predicate that **cannot** name the reader (`where:`, a static filter) is the
  same for everyone. Redact AFTER, so membership stays principal-independent.
- A predicate that **can** (`current_user`, `is_current_user`,
  `has_current_user`) is already per-principal. Redact BEFORE, or the row set
  becomes a per-row oracle on whatever field it names.

A new evaluation site must state which case it is and carry the matching test.

**The query-scope exception has a load-time detector.**
`appbuild.QueryScopeVisibilityConflicts` compares every compiled scope's
`entity.*` attributes against the properties any role can hide with `visible:`,
and warns per (scope, property). It treats `visible:` as a closed world (the
restricted set is the COMPLEMENT of what a role grants, so a property added
later is restricted automatically) and counts a conditional `when:` grant as
NOT granting.

The detector covers `query_scopes:` ONLY — it is driven by
`scopes.Compiled.Each`, and a view `condition:` is compiled elsewhere
(`internal/conditionlint`). A list `condition:` has the runtime protection and
not the load-time warning; a query scope has the warning and not the
protection.

The same split decides what may be PUSHED to the store. A per-user conjunct
must not become a SQL predicate over a redactable column, because the database
evaluates it below any redaction; a principal-independent one may. For a list
`condition:`, `lowerViewCondition` (`internal/httpapi/listpushdown.go`)
declines the pushdown for any property the reader does not see on every row.

Note that redacting first makes a NEGATED per-user condition match every row,
because Nil is uniform. The list grows rather than shrinks. That discloses
nothing — every row is treated identically — and is the accepted trade;
`TestViewCondition_RedactionDoesNotWidenTheList` records it so it is not
mistaken for a regression later.
