---
id: TKT-4FM1L5K
type: ticket
title: Run bounded triggers in the source write's transaction
kind: enhancement
priority: medium
effort: l
tags: needs-design
status: backlog
---

## Description

Run trigger outputs in the source write's transaction on postgres and sqlite, so
a source change and the entities, relations and properties its triggers derive
commit or roll back together. Answers GitHub issue #29 together with flows
`start: on: predicate` (`per_subject: one`), whose run is already stored in the
write's transaction.

## Today

- The cascade (relate, create, script, add_to_pile, notify) runs after the
source write commits (`entitymanager/manager.go`, create and update paths). A
failing output returns an error, but the source write and earlier outputs stay.
- A flow `on: predicate` `when:` reads only the subject's own properties. A
predicate over several entities needs a derived property kept by a trigger
script, which today runs after commit, so the chain is not atomic.

## Agreed design

1. A trigger runs wholly in the transaction or wholly after commit; it is
never split, so its outputs keep their order.
2. A trigger runs in the transaction by default when it is bounded: its
script outputs grant no `capabilities` (http, ai, mail, write_file, secrets,
tokens), none is `background: true`, and none appends records. Any other trigger
runs after commit, as today.
3. In the transaction: set, relate, create, check and scripts run inside the
source `Tx`. Any output error rolls back the source write and every earlier
output.
4. Scripts there run under a short deadline (about 1 s per trigger). Every
writer of the tenant waits on the postgres advisory lock meanwhile.
5. add_to_pile and notify are queued during the transaction and run after
commit; a rollback drops them (wire `jobs.WithDeferral`).
6. Nested cascades in the transaction get a depth limit and a write cap.
7. fs: best effort. Outputs run in order with no rollback; docs point to
sqlite for the guarantee.

## Open

- Opt-out key for a bounded trigger that must stay after commit.
- Behaviour change: a write whose bounded trigger fails now fails, where it
used to succeed with automation errors. Needs a release note.
- Exact deadline value.

## Before code

Threat model and design review.
