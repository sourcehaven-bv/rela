---
id: REV-UCRJ6HU
type: review-checklist
title: 'Review: Placeable Search and Analysis sidebar entries'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] ~~All tests pass (`just test`)~~ (N/A locally: ran the affected packages instead: dataentryconfig, dataentry, configedit, and frontend sidebar/configure vitest. All pass. The full suite runs in CI.)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A locally: only new tests were added to existing packages; CI enforces the floors)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-08F3Y0J RR-13ZABMT RR-23K8L1X RR-3N2WG92 RR-8DN0IEX
RR-9SM9ZMX RR-GTOZRZ9 RR-NQ5A3J7 RR-RXJVII7 RR-YIJAVKY RR-ZMFODES (design and
code review). The security review found nothing.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: TestNavAnalysis_ParseFromYAML; the browser check showed Tools › Checks linking to /analyze.
2. PASS: TestSidebarBuiltins_PlacedInNavigation (ops space) and TestPlacedBuiltins.
3. PASS: TestSidebarBuiltins_PlacedInNavigation (plain space).
4. PASS: TestValidatePlacedBuiltins.
5. PASS: GUIDE-data-entry updated and docs regenerated.

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-5WRJR12

## Final Checks

- [x] ~~Commit message explains the why, not just what~~ (N/A: not committed yet; the user decides when)
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] ~~Run `/pr` command to create PR and monitor CI~~ (N/A: deferred until the user asks for a PR)
