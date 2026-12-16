---
id: REV-2LQ3F5D
type: review-checklist
title: 'Review: Rename the old config file inside a project database'
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`): `go test` with and without the sqlite tag passes for the changed packages, `pkg/...` and `internal/archguard`
- [x] Lint clean (`just lint`): golangci-lint on the changed packages, default and sqlite builds, 0 issues; arch-lint and plimsoll pass
- [x] Comment lint gate clean (`just comment-lint`): `just comment-lint` and `just comment-body` pass
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A: not run locally on an overloaded machine; CI enforces the floors)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-LJNQ174, RR-KF1J54H, RR-P4QYYBL, RR-283F68U,
RR-MNDJQS7, RR-C4E81X5, RR-NUGU12S, RR-MSHKI37, RR-DDO1MAF

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** 1 PASS (TestRenameOldConfig_Document); 2 PASS
(TestLoader_Rename); 3 PASS (TestRenameOldConfig_Folder); 4 PASS
(TestRenameOldConfig_InUse).

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-OGJO26A

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
