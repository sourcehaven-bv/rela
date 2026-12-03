---
id: REV-YW5HF03
type: review-checklist
title: 'Review: Halyard UI S3: kanban board lens'
started: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (halyardui and all touched packages pass; two local-only failures unrelated to this diff: rela-desktop needs a built SPA, sqlitestore hit the 10m race timeout)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`) (no floor for halyardui; other floors unaffected)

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

**Review Responses:** RR-2C08WC0 RR-4193ZED RR-4K6R6ZD RR-4KS1PVR RR-5C5FDNM RR-5ESROXS RR-5LNJSA4 RR-5VQCAMW RR-A02XRNG RR-AAXTQJ6 RR-AUZGVEQ RR-CDZJEWX RR-D3OTYPT RR-FKM0EV9 RR-GZMAZHH RR-H5P3XG4 RR-JSVC74N RR-KRO0N1F RR-KT1Z3P9 RR-LN2OQ8V RR-QM0X2ET RR-QXBF3RS RR-TJZ73FS RR-VWK65D7 RR-W67NM29 RR-X172YH9 RR-YDO05A7

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
All PASS: lanes, swimlanes, counts and more, drop rules, move with preconditions, add in lane, live sub, as_of read-only, stubs (kanban_test.go and manual run in IMPL-Y1VX9M7).

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: internal UI module, not released)
- [x] ~~User-facing documentation updated~~ (N/A: internal UI module, not released)
- [x] ~~Docs-checklist marked as done~~ (N/A: no docs checklist)

**Docs Checklist:** N/A

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] ~~Run `/pr` command to create PR and monitor CI~~ (N/A here: PR opens after S1 merges; see TKT-UFV01M)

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
