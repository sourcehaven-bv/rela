---
id: PLAN-IA4LDYX
type: planning-checklist
title: 'Planning: Auto-approve Dependabot PRs'
started: "2026-12-02"
completed: "2026-12-02"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: `dependabot-auto-merge.yml` approves and auto-merges every Dependabot PR
after a vulnerability scan; comments in `dependabot.yml`. Out: govulncheck
PRs from `security.yml` (the App cannot approve its own PR); the ruleset.

**Acceptance Criteria:**
1. A Dependabot PR with a clean scan gets an App approval and auto-merge.
2. A PR where someone else made the last push gets no App approval.
3. A PR whose scan finds a vulnerability gets no App approval.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small workflow change)
- [x] Searched for existing libraries that solve this problem (`actions/dependency-review-action`)
- [x] Checked codebase for similar patterns or reusable code (existing auto-merge workflow)
- [x] Looked for reference implementations in other projects (`openvwr-dependabot-merge` in openvwr)
- [x] ~~Reviewed relevant rela concepts for prior art~~ (N/A: CI only)

**Research Doc:** N/A

**Existing Solutions:** extends `.github/workflows/dependabot-auto-merge.yml`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** before the App token is made, run
`dependency-review-action` against the PR's base and head SHAs; then
`gh pr review --approve` and `gh pr merge --auto` with the App token. The job
runs only when both the PR author and the event actor are Dependabot.
Rejected: a ruleset bypass for the App (skips required checks too);
patch/minor only (a human reads no dependency code for majors either).

**Files to modify:** `.github/workflows/dependabot-auto-merge.yml`,
`.github/dependabot.yml`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** the `pull_request_target` event; the job runs
only for author and actor `dependabot[bot]`. No PR code is checked out or run.

**Security-Sensitive Operations:** the App token approves and merges. It is
scoped to the two steps that use it. Conditions follow PROCEDURE-ojo4 1.1.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] ~~Integration test approach defined~~ (N/A: verified on the first live Dependabot PR after merge)

**Test Scenarios:** 1-3 above, observed on live Dependabot PRs.

**Edge Cases:** a human pushes to a Dependabot branch; scan fails; App token
fails (job stops, no approval).

**Negative Tests:** scan failure or foreign push leaves the PR for a human.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** a malicious release merges unreviewed. Mitigated by cooldown, SHA
pinning, CI, the scan, and the human approval of the fleet-manifest rollout.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: CI only; procedures updated in Atlas)
- [x] ~~Docs-checklist will be created~~ (N/A: chore)

**Documentation Impact:** N/A

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: design settled in PROCEDURE-ojo4 1.1, approved by the CISO)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review)

**Design Review Findings:** N/A
