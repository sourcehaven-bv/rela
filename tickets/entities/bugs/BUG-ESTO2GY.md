---
id: BUG-ESTO2GY
type: bug
title: TestProposalSweep_ConcurrentWrites gives fsstore a shorter sweep wait than production
description: The concurrent sweep test erased a renamed entity's proposals on fsstore because it used SecondLook where production waits LongLook.
priority: medium
effort: s
why1: The sweep erased the proposals of K-4 after its store rename and before the rename hook moved them to L-4.
why2: On fsstore the sweep cannot follow a rename, so a renamed row whose hook is pending looks deleted until the wait passes.
why3: The test gave its fsstore sweeper SecondLook while production gives fsstore LongLook, and its clock passes SecondLook on every read, so a hook a few milliseconds late looked minutes late.
why4: The test built its own sweeper and took the default wait instead of the wait that the wiring chooses for the store.
why5: A fake clock that advances per read breaks the premise the wait relies on (a hook ends within it), and nothing tied the test's wait to proposalSweepWait.
prevention: The concurrent test runs its renames with p.wait() like the other sweep tests, and TestProposalSweep_KeepsAPendingRename pins that a pending rename hook keeps its proposals until the wait.
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Description

`TestProposalSweep_ConcurrentWrites` failed once in the merge queue (run
50655310625): the proposals of `L-4` were erased while `K-4` was renamed to
`L-4` beside the sweep.

The sweep erases a row that is gone after `SweepDeps.Wait`. A store that records
renames (postgres, sqlite) lets the sweep follow the rename itself. fsstore
records none, so production gives it `LongLook` (24 h), longer than any hook.
The test built its sweeper on fsstore with the default `SecondLook` and a clock
that moves a minute on every read. A rename hook that ran a few milliseconds
after the store rename then looked minutes late, and the sweep erased the
proposals as for a lost hook.

Reproduced by delaying `ProposalKeeper.EntityRenamed` by 300 ms and spacing the
ticks by 60 ms: 1 of 5 runs failed with the CI signature.

No production data loss: on postgres the retired id is written in the rename's
transaction, and fs waits 24 h.

## Fix

The renames run in a subtest whose sweeper uses the production wait for its
store, and the clock jumps by that wait once after the writes are done. The
deletes and appends run in their own subtest with `SecondLook`.
`TestProposalSweep_KeepsAPendingRename` pins that a rename whose hook has not
run keeps its proposals until the wait.
