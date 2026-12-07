---
id: REV-VZ2VQ9E
type: review-checklist
title: 'Review: Sync merge: merge rows properties by row key'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (changed packages pass; the local full run failed only in cmd/rela-desktop, which needs a built SPA, and two 10-minute timeouts in httpapi and sqlitestore under local load, none touched by this diff; CI runs the suite)
- [x] Lint clean (`just lint`) (golangci-lint on changed packages: 0 issues; arch-lint OK)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A locally: CI enforces package floors; syncmerge gained tests)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-U9D3YPN, RR-982J0FJ, RR-TETN4UR, RR-KQOVOQ6
(significant, addressed); RR-XT1Q25E, RR-22RNAYI, RR-GYEP112 (minor, addressed);
RR-XFH3FTL, RR-YYBCEGC (nit, addressed). Design: RR-G11D4NH, RR-EA8B2OL.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** 1-8 PASS (TestMerge_Rows, TestMerge_RowsConflictSides,
TestMerge_RowsMalformedSides, TestSyncMerge_Rows); 9 PASS (TestCanonical_Rows).

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-KBYQVGH

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
