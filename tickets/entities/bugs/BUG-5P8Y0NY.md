---
id: BUG-5P8Y0NY
type: bug
title: ygows orphan-room tests race the async reap
description: Two ygows tests check the room count before the async reap of a failed upgrade has run.
priority: medium
why1: The tests read the room count right after the HTTP response, but the reap runs on a goroutine that reapAsync starts after the error response is written.
why2: The reap became asynchronous after these tests were written, and the tests kept assuming a synchronous reap.
why3: The tests check asynchronous cleanup once instead of waiting for the observable state.
why4: Nothing flags a one-shot assertion on state that a background goroutine changes.
why5: Test review does not apply the wait-for-observable-state rule (AM-fixture-timeouts-are-not-wall-clock) to third_party packages.
prevention: Assert asynchronous cleanup with Eventually on observable state; the fix applies it to both orphan-room tests.
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Description

`TestServeHTTP_UpgradeFailure_ReapsOrphanRoom` in `third_party/ygows` failed in
a merge group (run 50583164777) and passes locally. After a failed WebSocket
upgrade, `ServeHTTP` writes the error and calls `reapAsync`, which reaps the
room on its own goroutine. The test checks the room count as soon as the client
has the response, so on a loaded runner the reap has not run yet. The
`_IdleMode` variant has the same race.

## Fix

Wait for the reap with `assert.Eventually` in both tests.
