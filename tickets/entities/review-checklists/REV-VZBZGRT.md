---
id: REV-VZBZGRT
type: review-checklist
title: 'Review: Free the UI module tests from rela internals'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`; `TestChromeStyle_TargetsShippedClasses` needs the SPA build, absent in a fresh worktree, and fails the same on develop)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A: no production code changed; one test added in internal/httpapi)

**Comment findings.** None introduced; `go run ./tools/commentbody` and `just
comment-lint` are clean for the changed files.

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-4EOR17K (significant), RR-18CZ3L7, RR-30K7KQT,
RR-5WRXIEJ, RR-WTBUV6I (minor), RR-EDGHINY, RR-WN7ZBVL, RR-L3M18JP (nit). All
addressed.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: `TestUIModuleImportsOnlyPkg` passes with the exemption list deleted.
2. PASS: `go test ./internal/dataentry/...` green; the symlink and palette checks passed. Correction (#290): the helper rejects symlinks even without a nested root. The nested-root guarantee is tested separately by TestDir_NestedRootRefusesSymlinks in internal/rootfs.
3. PASS: no file under `pkg/` changed.

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: internal refactor)
- [x] ~~User-facing documentation updated~~ (N/A: internal refactor)
- [x] ~~Docs-checklist marked as done~~ (N/A: internal refactor)

**Docs Checklist:** N/A

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
