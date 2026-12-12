---
id: TKT-31MK2KR
type: ticket
title: Review UI for proposals
kind: enhancement
priority: high
effort: l
status: backlog
---

## Description

- A Proposals inbox listing changesets with proposer, source, model, age, op counts and a stale flag.
- A changeset page grouped by entity: new entities as cards with fields and relations, updates as property diffs with conflicts marked, deletes in red.
- Select per op, per entity or all; edit a proposed value before accepting; dependent ops follow a rejected create, shown before confirming.
- A pending-proposals badge on entity pages.
- Proposal content is untrusted and rendered with the same sanitising as entity content.
