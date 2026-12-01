---
id: REV-KTF2OUS
type: review-checklist
title: 'Review: Markdown fields in declarative webhooks'
started: "2026-12-01"
completed: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`): full run failed only on 10-minute timeouts in sqlitestore and httpapi under load average ~80; both pass alone (`go test -timeout 20m`); cmd/rela-desktop passes once the SPA is built
- [x] Lint clean (`just lint`): 0 issues on every tag; the memorybackend pass hit a go-command timeout under load and was rerun clean
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A locally: the run timed out under machine load before floors were evaluated; the CI coverage job gates it. New code has unit and route tests.)

**Comment findings.** `just comment-report` lists the advisory rules
(duplication, nil-contract, param-contract, restatement). They are not a merge
gate, but a finding your diff *introduces* should be fixed or suppressed — don't
grow the backlog.

Every rule is a heuristic over prose, so false positives are expected. To
suppress one, prefer the inline form on the declaration line, which travels with
the code and is reviewed in this diff:

```go
func f(p string) {} //commentlint:ignore param-contract  p is contained by Clone
```

Use `.commentlint.yml` (`ignore:` path globs, `allow-phrases:`) only when the
same prose recurs across many sites. A reason is required either way — an
unexplained suppression is a finding nobody can re-evaluate later.

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent), plus rela-security-reviewer
- [x] All critical review-responses addressed (none raised)
- [x] All significant review-responses addressed (none raised)
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** Design: RR-Y4JRXMT, RR-5R8GQQG, RR-JYHTZK3, RR-VGKTMUM,
RR-AHMPWOW, RR-MOQPI7Y. Code: RR-OMCP8ZJ, RR-5TN57AP, RR-11SUR5U, RR-8HHYA17,
RR-AA6I4PO. Security review: none.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** 1-2 PASS:
TestWebhookRoutes_MarkdownKeepsLinesInNewContent and manual server run. 3-5
PASS: TestValidateWebhooks markdown cases and manual refused load.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-RFTHQFG

## Final Checks

- [x] ~~Commit message explains the why, not just what~~ (N/A: maintainer convention is minimal commit messages; the why is in this ticket)
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI (PR opened before the ticket; CI watched by Auto-fix)

<!--
Deliberately NOT tracked here: the PR URL and whether CI passed.

Both post-date this checklist. `/pr` requires the ticket to be `done` and
validating clean before it opens the PR, and a `done` review-checklist may have
no unchecked items — so an item asking for the PR URL can only be satisfied by a
PR that does not exist yet. Checking it early would mean asserting "CI passed"
before CI ran, which turns the checklist from evidence into a formality.

GitHub records both authoritatively, and the branch and commit messages carry
the ticket ID, so the ticket-to-PR link is recoverable without duplicating it
here. See TKT-UFV01M. -->
