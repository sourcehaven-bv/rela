---
id: PLAN-SN1XG2B
type: planning-checklist
title: 'Planning: Run Dependabot auto-merge on pull_request'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: the trigger of `dependabot-auto-merge.yml` and its comments. Out: the
job's conditions and steps, which stay as in TKT-84KF4FO.

**Acceptance Criteria:**
1. A Dependabot PR starts the workflow without a startup failure.
2. A Dependabot PR with a clean scan gets an App approval and auto-merge.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: one-line trigger change)
- [x] Searched for existing libraries that solve this problem (GitHub's Dependabot docs use `pull_request`)
- [x] Checked codebase for similar patterns or reusable code (existing workflow)
- [x] ~~Looked for reference implementations in other projects~~ (N/A: GitHub's documented pattern)
- [x] ~~Reviewed relevant rela concepts for prior art~~ (N/A: CI only)

**Research Doc:** N/A

**Existing Solutions:** GitHub's documented Dependabot automation pattern.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** change `on: pull_request_target` to `on:
pull_request`. Store `APP_ID` and `APP_PRIVATE_KEY` as Dependabot secrets.
Rejected: re-allowing `pull_request_target` in the repository policy, which
turns off a GitHub security default for every workflow.

**Files to modify:** `.github/workflows/dependabot-auto-merge.yml`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** the workflow file now comes from the PR head.
The job runs only when author and actor are `dependabot[bot]`, so only
Dependabot-authored workflow content reaches the App token.

**Security-Sensitive Operations:** the App token approves and merges, as before.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] ~~Integration test approach defined~~ (N/A: verified on the next live Dependabot PR)

**Test Scenarios:** 1-2 above, observed on a live Dependabot PR.

**Edge Cases:** Dependabot secrets missing: token step fails, no approval.

**Negative Tests:** a PR by a human skips the job.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** a Dependabot github-actions bump changes this file. It only
changes pinned SHAs, which are scanned and pass CI as before.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: CI only)
- [x] ~~Docs-checklist will be created~~ (N/A: chore)

**Documentation Impact:** N/A

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: trigger change within the design of TKT-84KF4FO)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review)

**Design Review Findings:** N/A
