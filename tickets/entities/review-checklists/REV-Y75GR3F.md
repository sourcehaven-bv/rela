---
id: REV-Y75GR3F
type: review-checklist
title: 'Review: Sanitise webhook markdown on the server'
started: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`): affected packages pass locally (ingest, htmlmd, subscription, lua, httpapi); the full suite runs in CI
- [x] Lint clean (`just lint`): golangci-lint clean on the changed packages, arch-lint and markdownlint clean
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A locally: new code is fully covered by new tests; CI enforces the floors)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** Design: RR-EF1W3JM, RR-MTPMYNB, RR-60OEXB7, RR-LIATZGM, RR-GVZ9W80, RR-W8PDSLP. Code: RR-MBCLHOY, RR-FIDL4O0, RR-VUZ34WT, RR-807S91E, RR-ZE8SQJA (deferred), RR-NWTKL6H, RR-1PTIPLI (wont-fix). CISO: RR-V8TQWEC, RR-3ALAE79.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** 1 PASS (TestWebhookRoutes_SanitizesBody); 2 PASS (TestInterpolateBody_Sanitize); 3 PASS (TestSanitizeMarkdown); 4 PASS (TestSanitizeMarkdown_FailsClosed); 5 PASS (TestFromHTML_AngleBracketsStayReadable).

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-OF0KWDQ

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
