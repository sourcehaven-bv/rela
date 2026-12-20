---
id: BUGA-8FQ43YB
type: bug-analysis-checklist
title: 'Analysis: ygows orphan-room tests race the async reap'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally: a 20 ms sleep at the start of the reap goroutine in `reapAsync` makes both `TestServeHTTP_UpgradeFailure_ReapsOrphanRoom` tests fail every run.
- [x] Minimal reproduction steps documented: `go test -run TestServeHTTP_UpgradeFailure_ReapsOrphanRoom ./third_party/ygows/` with the sleep above.
- [x] Environment/conditions noted: a loaded CI runner (merge group run 50583164777); 30 local runs without the delay pass.

## Root Cause

- [x] Immediate cause identified (why1): the tests read the room count right after the HTTP response, but the reap runs on a goroutine started after the error is written.
- [x] Contributing factors found (why2-3): the reap became asynchronous (`reapAsync`) after the tests were written; the tests still assumed a synchronous reap.
- [x] Systemic cause explored (why4-5): tests of asynchronous cleanup check once instead of waiting for observable state; AM-fixture-timeouts-are-not-wall-clock covers the rule.

## Fix Planning

- [x] Fix approach determined: wait for the room count to reach zero with `assert.Eventually`.
- [x] Regression test planned: the two tests themselves, verified with the injected delay.
- [x] Related areas checked for similar issues: the other tests in orphan_room_test.go call `evictIdleRoom` synchronously and are not affected.
