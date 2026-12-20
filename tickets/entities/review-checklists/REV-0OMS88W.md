---
id: REV-0OMS88W
type: review-checklist
title: 'Review: Unguarded copies write mapped fields without the field write check'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (entitymanager and httpapi locally; CI runs the full suite)
- [x] Lint clean (`just lint`) (golangci-lint on entitymanager and httpapi)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`) (tests added; no package lost tests)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-S8AV7TQ RR-I73SBP7 RR-BMW2T4C RR-ZGX6TID RR-TRINDAV
RR-26M8HMC RR-MVP75FT

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** PASS: an unguarded or cross-entity guarded copy refuses a
mapped field outside the caller's grant with 403, also when the refusal starts
inside the transaction; computed values are not judged.

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug fix; guides updated directly)
- [x] ~~User-facing documentation updated~~ (N/A: the copy now follows the documented field rules; no new behavior to describe)
- [x] ~~Docs-checklist marked as done~~ (N/A: bug fix)

**Docs Checklist:** N/A

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
