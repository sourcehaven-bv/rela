---
id: PLAN-DV8DTBW
type: planning-checklist
title: 'Planning: Publish @sourcehaven-bv/rela-client to npm from release.yml'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** See TKT-ZUK4H4O. In: two npm jobs in `release.yml`, the package's
`repository` field, README and `docs/releasing.md`. Out: prerelease tags,
npmjs.com settings, the first manual publish, a `v*` tag ruleset.

**Acceptance Criteria:**
1. A stable tag publishes `<tag without v>` with provenance (first live tag).
2. A `-alpha` tag publishes nothing (job `if:`).
3. A rerun for a published version succeeds without publishing (`npm view` check).
4. Only `npm-publish` has `id-token: write` (grep in review).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small CI change; npm docs read directly)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** npm trusted publishing (OIDC) and its documented GitHub
Actions setup; `release.yml` already derives the released tag from GoReleaser
metadata (`needs.release.outputs.tag`) and keeps tag values in `env:`. The
`sbom` job is the pattern for a separate post-release job.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** See the Approach section of TKT-ZUK4H4O.

**Files to modify:** `.github/workflows/release.yml`,
`frontend/packages/rela-client/package.json`,
`frontend/packages/rela-client/README.md`, `docs/releasing.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** The tag (from GoReleaser metadata), validated by
the allowlist regex `^[0-9]+\.[0-9]+\.[0-9]+$`; the artifact, checked by sha256
against a job output; the registry response, matched exactly.

**Security-Sensitive Operations:** Minting an OIDC token and publishing. See the
threat model in TKT-ZUK4H4O.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] ~~Integration test approach defined (not just unit tests)~~ (N/A: a live publish cannot run in CI; verified on the first stable tag)

**Test Scenarios:** actionlint; pack steps run locally; `npm publish --dry-run`
on the tarball.

**Edge Cases:** dispatch from a branch (skipped); prerelease tag (skipped);
version already published (skipped); registry error (fails); artifact replaced
(sha mismatch fails); npm older than 11.5.1 (fails).

**Negative Tests:** Run the version check script locally with an invalid tag and
with a mismatched sha.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Tarball publishing with OIDC is unverified by docs; mitigated by the
`NPM_PUBLISH` gate and rerunning failed jobs (artifact kept 7 days).

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore ticket)

**Documentation Impact:** package README (versions), `docs/releasing.md` (npm).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** listed as review-responses on TKT-ZUK4H4O.
