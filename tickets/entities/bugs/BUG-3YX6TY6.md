---
id: BUG-3YX6TY6
type: bug
title: 'Changeset store: expiry unchecked on decisions and caps bypassed by withdrawing'
description: Changeset decisions accept any expiry, and a proposer can fill the store by withdrawing changesets in a loop.
priority: high
effort: s
why1: ApplyComplete and ApplyReject stored the caller expiry without CheckExpires, and the cap queries counted only live statuses.
why2: The expiry check was added to Create and Transition only, and the caps were designed as a limit on open work, not on stored rows.
why3: The conformance suite tested each cap and the expiry bound on one path each, so no test covered a decision with a bad expiry or a create and withdraw loop.
why4: The limits were reviewed per method, not by asking how one proposer could fill the store or keep content past its limit.
why5: The store landed before its callers, so no caller exercised a decision or a withdrawal end to end.
prevention: The conformance suite now runs both cases on every backend (DecisionChecksExpiry, WithdrawFreesNoCap).
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

The review of the changeset store found three gaps to close before the service
is wired.

- `CompleteOps` and `RejectOps` accept any expiry: past `MaxLifetime`, in the past, or zero (sourcehaven-bv/rela#405).
- The per-proposer caps count only open and submitted changesets. One proposer can create and withdraw in a loop until the store reaches `MaxChangesets`, and everyone then gets `ErrFull` (sourcehaven-bv/rela#406).
- The threat model in PLAN-V19EY5M names advisory locks and a `DropEntity` method that do not exist (sourcehaven-bv/rela#407).

## Fix

- `RejectOps` runs `CheckExpires`. `CompleteOps` cuts a too long expiry and ignores a past one, because the apply already happened.
- Withdrawn and stale changesets count against the per-proposer cap, and expire within 7 days.
- The plan matches the code, and TKT-1D3WNR8 records when `PurgeEntity` and `PurgeProposer` are called.
