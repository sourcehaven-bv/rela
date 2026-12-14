---
id: TKT-DIQO7D9
type: ticket
title: Plan changeset ops in entitymanager
kind: enhancement
priority: high
effort: l
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

Plan one proposed op as the proposer, without committing anything: ACL and
client ceiling, field and relation gates, structural validation, transition
rules. No automation, audit record or store write. Plan returns the op to store,
with its allocated id, the base values and the warnings.

- Ops may reference ids created earlier in the same changeset.
- A sequential id allocated for a proposal is skipped by live creates.
- A refused op gets the error an ordinary write by the same principal gets. A conflict with an earlier op has its own error.

TKT-A00VEE0 applies the accepted ops. See DEC-IVGE7QW.
