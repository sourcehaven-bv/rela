---
id: REV-I19OTLB
type: review-checklist
title: 'Review: Publish @sourcehaven-bv/rela-client to npm from release.yml'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] ~~All tests pass (`just test`)~~ (N/A: no Go changes; rela-client unit tests pass, CI runs the rest)
- [x] Lint clean (`just lint`) (actionlint and markdownlint clean on the changed files; no Go changes)
- [x] ~~Comment lint gate clean (`just comment-lint`)~~ (N/A: no Go or TS changes)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A: no Go changes)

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

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-9QDTNWM RR-DYO4QUA RR-VRR2G1F RR-HSHXWPW RR-V4EMLVF
RR-J7A74JQ RR-79NFUIP RR-L9HOV2V (all addressed). Design review findings are
linked to TKT-ZUK4H4O as well.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS locally (pack and dry-run publish); the live OIDC publish is checked on the first stable tag.
2. PASS: job `if:` excludes tags containing `-`; the regex rejects `v26.12.0-alpha`.
3. PASS: `npm view` returns exactly the version for an existing version, so the job skips.
4. PASS: only `npm-publish` declares `id-token: write`.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: chore ticket)
- [x] User-facing documentation updated
- [x] ~~Docs-checklist marked as done~~ (N/A: chore ticket)

**Docs Checklist:** <!-- e.g., DOCS-xxxx -->

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI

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
