---
id: TKT-EQFIU0S
type: ticket
title: Split updates and deletes into prepare, write and follow-up
kind: refactor
priority: high
effort: m
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

Split updates and deletes in `entitymanager` into three phases: prepare, write
in the transaction, follow up after the commit. No behaviour change.

TKT-A00VEE0 applies several ops in one transaction. It prepares all of them
first, writes them together and runs the follow-ups after the commit. Today
`updateCore` and the family, soft and face deletes run the three phases in one
function, so they cannot be combined.

- `updateCore`: validation, automations and transitions; the checked write; the row refs and the cascade.
- Family, soft and face delete: authorization and channel guards; the transaction body; versions (not for a soft delete) and notifications.
