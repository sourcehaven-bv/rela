---
id: REV-OWK6L6Y
type: review-checklist
title: 'Review: Split data-entry.yaml into shared and per-UI sections'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`; changed packages pass locally, `TestChromeStyle_TargetsShippedClasses` needs the SPA build; full suite in CI)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`; new code has tests, checked in CI)

**Comment findings.** None introduced.

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-02V91L3 RR-061TDKQ RR-1L6U8BP RR-1MH8LQX RR-3UFSYVZ
RR-42INLYO RR-45EF13H RR-4XZQ9IM RR-549NQL7 RR-6VTGT8V RR-7U2OJ7I RR-BWPLKRA
RR-E1PM63T RR-FFUPHFZ RR-GFKJBXF RR-HQR9A94 RR-HRDUD50 RR-HXH8U8M RR-LYT8QK8
RR-NJCHJ8U RR-PPA6K03 RR-QEQJKWW RR-QRJIZEZ RR-R3FT5I1 RR-S87MCEQ RR-VEFTCMX
RR-WR21E3D RR-Z4WGBPS RR-Z7C42LU

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** 1-5 PASS; evidence in IMPL-N0K0TNG.

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-1R8686F

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
