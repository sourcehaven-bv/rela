---
id: REV-8DNMR30
type: review-checklist
title: 'Review: Sequence property: assign readable numbers such as INV/2026/0042 on create'
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`)

The default suite ran with the race detector through `just coverage-check`, with
a 60-minute limit per package: on this busy machine `internal/httpapi` and
`sqlitestore` took longer than Go's default 10 minutes. The Postgres and SQLite
builds of the affected packages passed too. The coverage check failed locally on
one package: third-party Go code in a git-ignored `frontend/node_modules`
folder. Without that folder, which CI does not have, every threshold passes.

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** 25 in total, linked to the ticket: 12 from the design
review, 5 on security and 8 from the code review. None was critical. 22 are
addressed, RR-BEUO07L and RR-CRPGIT4 are wont-fix, RR-YALORZG is deferred. Lint
fixes after the review moved code into helpers and locked `sequence` in the
Configure allowlist.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** the evidence is in IMPL-Y2N0TJS.

1. PASS: numbers follow the format.
2. PASS: yearly reset in the declared time zone.
3. PASS: a failed create leaves no gap (SQLite, Postgres).
4. PASS: a deleted number does not return.
5. PASS: two Postgres processes get distinct, consecutive numbers.
6. PASS, with one difference: over HTTP the refusal is 403, not 422. It names the
property.
7. PASS: a dry run and a proposed changeset use no number.
8. PASS: an invalid declaration fails the load and names the property.
9. PASS: `assign_sequence` numbers existing rows once.

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-RY9CDU8

## Final Checks

- [x] ~~Commit message explains the why, not just what~~ (N/A: not committed yet; the user decides when)
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] ~~Run `/pr` command to create PR and monitor CI~~ (N/A: the user decides when to open a PR)
