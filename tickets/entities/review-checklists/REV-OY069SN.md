---
id: REV-OY069SN
type: review-checklist
title: 'Review: MCP tool results send raw backend error text over HTTP'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (affected packages: mcp, mcpwire, dataentrywire, httpapi, flowcfg, flowengine, entitymanager, affordances, lua, script; CI runs the full suite)
- [x] Lint clean (`just lint`) (golangci-lint on the changed packages, arch-lint)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained~~ (N/A locally: the change adds tests and no package; CI enforces the floors)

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

- [x] ~~Run `/code-review` command~~ (N/A: reviewed by the rela-security-reviewer agent, the relevant lens for a disclosure fix)
- [x] All critical review-responses addressed (none)
- [x] All significant review-responses addressed (RR-G2XGIJM, RR-KXOYII6 addressed; RR-0RWAA60 deferred: pre-existing, shared with the HTTP actions API, root cause in the Lua bindings)
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-G2XGIJM, RR-KXOYII6, RR-CM9T7IV (addressed);
RR-0RWAA60, RR-99RYN5T, RR-813E480 (deferred)

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** PASS: no backend text in remote MCP tool results
(TestRemoteMCP_BackendFaultHidesText). PASS: refusals keep their text
(TestToolErrorResult_RefusalsKeepText, existing tool tests). PASS: guard test
(TestNoErrorTextOutsideClientErrors).

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug fix)
- [x] ~~User-facing documentation updated~~ (N/A: bug fix)
- [x] ~~Docs-checklist marked as done~~ (N/A: bug fix)

**Docs Checklist:** <!-- e.g., DOCS-xxxx -->

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI (PR opened after done)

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
