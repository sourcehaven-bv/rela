---
id: TKT-7RBD1HO
type: ticket
title: Proposers can infer that a hidden entity was deleted
kind: enhancement
priority: high
effort: m
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

A proposer must not learn that an entity was deleted when they may no longer
read it. Whether an entity exists is a secret (AGENTS.md). TKT-VZWBK1G hides a
delete in the status, but two signals remain:

- **Withdrawal:** a delete can end the review of a changeset. A withdrawal is
then refused. While the hidden entity exists undecided, it succeeds.
- **Retention:** a changeset whose targets were all deleted disappears after 7
days. Otherwise a submitted one stays for 30 days.

Production has no changeset store yet, so nothing leaks today. This must be
fixed before TKT-45J3MAF turns the store on.

## Requirements

- For a proposer who cannot read all entities of a changeset, no answer differs
between a hidden entity and a deleted one, while no reviewer accepts a change on
it. An accepted change shows that its entity existed when the review began. This
covers show, list, submit, withdraw, opening a changeset, the limits on open
changesets, and the moment a changeset disappears.
- The copied content of a deleted entity still goes within the period that the
purge rules require. A longer retention of the changeset must not keep it.
- The design looks for other signals of the same kind, such as the result of a
later change to the same changeset.
- A test compares every answer for a hidden and a deleted target, over the whole
life of the changeset.

If a fix changes the withdrawal or retention rules in a way that users notice,
that choice goes to Jeroen first, with a recommendation.
