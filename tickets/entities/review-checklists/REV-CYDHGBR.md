---
id: REV-CYDHGBR
type: review-checklist
title: 'Review: dataentry catch-all 422s send raw backend error text'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (httpapi, entitymanager and git locally; CI runs the full suite)
- [x] Lint clean (`just lint`) (golangci-lint on httpapi, entitymanager and git)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`) (tests added; no package lost tests)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-QMQF18R RR-654QMCN RR-H2UDG7H RR-SIBETN1 RR-7MUOW52
RR-2C63ZW0 RR-OMGBCO2

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** PASS: backend faults on the listed routes answer 500
without internal text; typed client refusals keep their 4xx and message.

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug fix; guides updated directly)
- [x] ~~User-facing documentation updated~~ (N/A: error responses only; no documented contract changes)
- [x] ~~Docs-checklist marked as done~~ (N/A: bug fix)

**Docs Checklist:** N/A

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
