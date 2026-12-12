---
id: REV-RD4QET5
type: review-checklist
title: 'Review: Validation rules that did not run are reported nowhere'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (the affected packages: validation, validator, predicatefns, predicate, filter, cli, mcp, appbuild, projectsetup, httpapi, writerule, analysis, flowcfg, affordances, queryplan, pkg; full suite runs in CI)
- [x] Lint clean (`just lint`) (golangci-lint on the changed packages)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A locally: machine load too high for a full coverage run; CI enforces the floors and every new function has tests)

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

**Review Responses:** RR-Q0MOH0P, RR-EVBNZYI (critical, addressed); RR-45G3VCW,
RR-NGKH1GV (significant, addressed); RR-PW5O75N, RR-LJF77UC, RR-D69QIRV,
RR-VGIJE50, RR-K77AK4U, RR-ZBIQUIN (minor, addressed); RR-3CTZA2Q (minor,
wont-fix with reason); RR-8TLQ424, RR-1BDF6ZF (nit, addressed).

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**

- Broken clause refused at load, naming rule and clause: PASS (TestCheckRules, manual `rela validate` and `rela list`).
- Rules that did not run appear in CLI JSON and MCP: PASS (TestAnalyzeValidations_JSONCarriesRuleErrors, TestAnalyzeValidations_ReportsRulesThatDidNotRun, manual `analyze validations -o json`).
- MCP never says all passed when a rule did not run: PASS (same MCP test).
- has_relation / count_relations name their replacement: PASS (TestCheckRules).
- Every in-repo schema still loads: PASS.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug)
- [x] User-facing documentation updated (GUIDE-schema: load-time checks, relations in conditions, errors list)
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
