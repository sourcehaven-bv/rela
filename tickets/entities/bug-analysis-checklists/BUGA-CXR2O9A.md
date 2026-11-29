---
id: BUGA-CXR2O9A
type: bug-analysis-checklist
title: 'Analysis: TestGoldenParity pile routes fail with -tags postgres'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally
- [x] Minimal reproduction steps documented
- [x] Environment/conditions noted

`RELA_TEST_DATABASE_URL=postgres://...` then `go test -tags postgres
./internal/dataentry -run TestGoldenParity`. Fails on 13 pile routes
(decl-header and decl-jwt). The log shows "piles: store is not a pgstore; piles
are kept in memory". Same on origin/develop. Passes without the tag.

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

The backend is right and the goldens are right. The fixture seeds piles into the
cache-directory KV, which only the default build reads for a memstore.

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues

Add `Collaborators.Piles` and `appbuildtest.WithPileStore`, and pass the seeded
store in from `seedGoldenPiles`. The golden test itself is the regression test
under both builds. Comments and channels are already injected; leases are not
seeded by the fixture, so no other golden depends on build-tag wiring.
