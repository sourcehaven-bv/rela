---
id: PLAN-2UG62SO
type: planning-checklist
title: 'Planning: Update stale gitleaks ignore entries after the history rewrite'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the ten gitleaks findings in GitHub issue 274 and the header of
`.gitleaksignore`. Out: the semgrep findings (issue 275) and changes to the scan
workflow.

**Acceptance Criteria:**
1. Every finding is judged on its value. Test: read the matched line in the commit that the finding names.
2. Each false positive has one entry with a reason. Test: read the diff.
3. No findings remain. Test: run the scan on a fresh clone that has this change.
4. The header warns about a history rewrite. Test: read the header.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small configuration change)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: no library involved)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: the scanner has one documented ignore file)
- [x] ~~Reviewed relevant rela concepts for prior art~~ (N/A: no product concept involved)

**Research Doc:** N/A

**Existing Solutions:** `.gitleaksignore` from TKT-CATTFF, with one fingerprint
and reason per finding.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] ~~Dependencies identified (packages, APIs, types)~~ (N/A: none)

**Technical Approach:** Replace each recorded commit hash with the current hash
of the same commit, and add entries for the vendored mermaid bundle.

Rejected: changing the values, because the scan reads the full history.
Rejected: fingerprints without a commit hash. They survive a history rewrite,
but they also hide a later real finding on the same line of the same file.

**Files to modify:** `.gitleaksignore`

## Security Considerations

- [x] ~~Input sources identified (user input, config, external APIs)~~ (N/A: no code and no input handling)
- [x] ~~Input validation approach defined (allowlist preferred over blocklist)~~ (N/A: no code and no input handling)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: no code and no input handling)

**Input Sources & Validation:** None.

**Security-Sensitive Operations:** An ignore entry hides a finding. Each entry
therefore covers one rule on one line of one file in one commit.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] ~~Negative test cases defined (invalid input, error conditions)~~ (N/A: no code and no input handling)
- [x] ~~Integration test approach defined (not just unit tests)~~ (N/A: the scan itself is the test)

**Test Scenarios:** Run gitleaks 8.30.1 with the arguments of
`security-scan.yml` on a fresh clone, before and after the change.

**Edge Cases:** The ignore file and the text of this ticket are scanned too, so
the scan runs on the final commit.

**Negative Tests:** N/A.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** An entry could hide a real credential. Mitigation: the origin of
every value was checked. A later history rewrite makes the entries stale again.
The findings then come back, so this fails in the safe direction.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: CI only)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore without user-facing docs)

**Documentation Impact:** N/A. The header of `.gitleaksignore` is the
documentation.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: ignore entries only; this ticket was written after the fix)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)

**Design Review Findings:** N/A
