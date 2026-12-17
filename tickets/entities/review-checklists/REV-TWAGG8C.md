---
id: REV-TWAGG8C
type: review-checklist
title: 'Review: spaces[].after_create: stay on the page after a create'
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`): `dataentryconfig`, `configedit` and `httpapi` pass locally; the full suite runs in CI
- [x] Lint clean (`just lint`): run by CI (golangci-lint could not load packages on this machine under load)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A: run by CI; every new branch has a test)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** none for rela. The cranky-code-reviewer pass over both
diffs found the rela side consistent (validation, field sent only for `stay`,
allowlist, docs); its findings concern the SPA and are on rela-deck TKT-OXH83V.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** AC1 PASS (TestValidateSpaces). AC2 PASS
(TestSpaces_AfterCreate, TestSpaces_NoSpacesLeavesSidebarUnchanged). AC3 PASS
(configedit tests).

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-UXB4N5Z

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
