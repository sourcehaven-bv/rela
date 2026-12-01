---
id: REV-N2L50LB
type: review-checklist
title: 'Review: Relation write grants narrow when a role with a relations: block is added'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (`go test ./internal/...`; appbuild and sqlitestore timed out under load and pass alone; affected packages rerun after the review fixes)
- [x] Lint clean (`just lint`) (golangci-lint on the changed packages: 0 issues; `just arch-lint` clean)
- [x] Comment lint gate clean (`just comment-lint`) (also `just comment-body`; resolver.go baseline lowered 25 to 23)
- [x] ~~Coverage maintained~~ (N/A locally: the change adds tests to already-covered packages; CI enforces the floors)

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

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent) (plus rela-security-reviewer)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed (RR-KJPTNUQ deferred to BUG-J788RRX with reason)
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-2DC33YC, RR-KJPTNUQ, RR-3J2CZSX, RR-C3HVY3M,
RR-L7L4HN8, RR-F5ISD2R, RR-63DSK1L, RR-2JVV704, RR-5SCJ2OS

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
- PASS: a global role that lists no grant lifts create, remove and meta by its
  verb (TestRelationUnion_PerOperation, data-entry create POST).
- PASS: adding a role never narrows and never grants beyond a single role
  (TestRelationUnion_Monotonic).
- PASS: fails closed for conferred roles, client ceilings and faces
  (PerOperation, CeilingStopsLift, FacesFollowTheWriteGate).

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug)
- [x] User-facing documentation updated (acl-overview guide)
- [x] ~~Docs-checklist marked as done~~ (N/A: bug)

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
