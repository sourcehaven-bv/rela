---
id: PLAN-6YWRC7S
type: planning-checklist
title: 'Planning: Changelog page on the docs site from GitHub releases'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: a generated changelog page in the mkdocs site, built from GitHub
releases during the Pages build; a rebuild after each release. Out: editing
docs/ or docs-project/, a CHANGELOG file in the repo.

**Acceptance Criteria:**
1. The Pages build renders /changelog/ with one section per published release, newest first (CI step greps for a release heading).
2. The site rebuilds when the Release workflow completes or a release is published.
3. `mkdocs build --strict` passes with and without release data.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small site change)
- [x] Searched for existing libraries that solve this problem (mkdocs hooks with File.generated cover it; no plugin needed)
- [x] Checked codebase for similar patterns or reusable code (goreleaser already writes grouped changelogs into each release body)
- [x] ~~Looked for reference implementations in other projects~~ (N/A: trivial transform)
- [x] ~~Reviewed relevant rela concepts for prior art~~ (N/A: build tooling only)

**Research Doc:** N/A

**Existing Solutions:** goreleaser `changelog:` in .goreleaser.yaml writes the
"## Changelog" section that the hook parses.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** pages.yml fetches the releases with `gh api --paginate
--slurp` into a temp file. A mkdocs hook (site/hooks/changelog.py) reads it via
RELA_RELEASES_JSON and adds a generated changelog.md. It keeps the "##
Changelog" entries, drops commit hashes, authors and dependency bumps, and links
PR numbers. Rejected: a third-party mkdocs plugin (extra dependency) and a
committed CHANGELOG.md (manual edits). Releases are made with GITHUB_TOKEN,
which fires no release event, so pages.yml also runs on workflow_run of Release.

**Files to modify:** .github/workflows/pages.yml, site/mkdocs.yml,
site/hooks/changelog.py, site/theme/base.html

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Release bodies from the GitHub API contain
commit titles. The hook HTML-escapes each entry and backslash-escapes markdown
link and emphasis characters, so a title cannot inject markup or scripts.

**Security-Sensitive Operations:** The fetch uses the job's read-only
github.token. No third-party scripts are added.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** Local strict build with real release data and without it; CI
check greps the rendered page for a release heading.

**Edge Cases:** Releases without a Changelog section show "No user-facing
changes listed"; drafts are skipped; pre-releases are labelled.

**Negative Tests:** Missing RELA_RELEASES_JSON renders a placeholder instead of
failing.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A change in goreleaser's changelog format would empty the lists; the
release links remain. Effort: s.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: the page is the documentation)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: no doc changes)

**Documentation Impact:** N/A

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: four-file build change; covered by code review)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)

**Design Review Findings:** N/A
