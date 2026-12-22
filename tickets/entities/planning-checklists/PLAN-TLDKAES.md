---
id: PLAN-TLDKAES
type: planning-checklist
title: 'Planning: Weekly mutation sweep that files issues for unguarded code'
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: a weekly sweep of `internal/acl`, `internal/visibility` and
`internal/predicate`, a baseline, and one issue per package. Out: a gate on pull
requests, other packages, code behind build tags, and tests for the existing
backlog.

**Acceptance Criteria:**

1. A mutant that no test notices and that the baseline lacks is a finding, also when it has no verdict.
2. A broken sweep never reports `clean` and never closes an issue.
3. One issue per package is created, updated and closed; a failed lookup files nothing.
4. The write token is not in the environment of the job that runs mutated code.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: gremlins was tried on `internal/acl` first, which settled the approach)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:**

N/A

**Existing Solutions:**

gremlins v0.10.0 does the mutation. The issue handling follows `fuzz-sweep.yml`
and `security-scan.yml`. The baseline follows `tools/commentbody`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

See the ticket. Rejected: a run on every pull request (takes minutes, and most
survivors are not defects), and gremlins ids in the baseline (they move when a
function is edited).

**Files to modify:**

`tools/mutsweep/`, `scripts/mutation-issues.sh`,
`.github/workflows/mutation-sweep.yml`, `justfile`, `AGENTS.md`

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**

The gremlins JSON report and the source lines it names. See the threat model in
the ticket.

**Security-Sensitive Operations:**

`issues: write` in the filing job only.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**

1 and 2: table tests on `Compare`. 3: the script against a fake `gh`. 4: read
the workflow. The sweep also runs on the pull request that adds it.

**Edge Cases:**

Moved lines, equal lines, an accepted id on other code, a mutant that is no
longer covered.

**Negative Tests:**

Unreadable report, nothing tested, nothing killed, too many timeouts, failed
issue lookup, missing report.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**

A busy runner can time out mutants. The sweep retries them, and calls the run
broken above 5%.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: created during review)

**Documentation Impact:**

AGENTS.md ~~ (N/A: AGENTS.md changes)

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:**

Two critical and five significant findings changed the design before coding:
status per package, filing on every outcome, uncovered mutants in the baseline,
identity by source line, new mutants without a verdict as findings, pinned
flags, and safe issue lookup.
