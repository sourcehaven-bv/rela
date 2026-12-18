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

## Default write mode

TKT-TKAKN03 shipped `writes:` with the default `live` everywhere, because a
refused write could not yet be stored or reviewed. When this page works end to
end, change the defaults that DEC-IVGE7QW asks for:

- A scheduled script with the `ai` capability proposes unless it says
`writes: live`.
- The agent baseline in the default configuration sets `writes: propose`.

Show bidirectional control characters and other invisible characters in a
proposed value as visible marks, so a reviewer sees what they accept.
