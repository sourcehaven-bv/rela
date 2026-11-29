---
id: PLAN-1JX60V5
type: planning-checklist
title: 'Planning: Marketing site and docs restructure'
started: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: an mkdocs site with a custom theme under `site/`, a GitHub Pages deploy
workflow, a restructured docs nav, tutorials rebuilt as rela-docs manuals with
screenshots, a testing guide, a course curriculum example, an API overview, and
a reference JWT proxy script. Out: splitting the 12,000-line data entry guide,
removing Pratique mentions from Go code, and CLI help wording.

**Acceptance Criteria:**
1. `just site` builds in strict mode, so a broken link fails it. Test: CI runs
   `mkdocs build --strict` on every PR that touches `docs/` or `site/`.
2. `just docs-tutorials` builds both manuals with screenshots. Test: one-time
   manual run; it needs Chrome, so CI does not run it.
3. The site loads no third-party scripts. Test: load a mermaid page and list
   non-origin resources in the browser.
4. The proxy signs requests that rela-server accepts. Test: one-time manual
   check; a direct API call gets 401, the same call through the proxy gets 200.
5. Every command in the tutorials runs. Test: one-time manual run of each bash
   block in a scratch project.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: the docs generator choice is mkdocs, the repo's existing docs format is plain markdown)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
mkdocs renders the existing `docs/` tree without changes. The tutorials reuse
rela-docs (`internal/docscapture`) for screenshots instead of hand-made images.
The positioning follows comparable open-source backend project sites.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
mkdocs with `docs_dir: ../docs` and a custom theme. Pages deploys from
develop. Tutorials are `manual.md` plus a project directory built by
`just docs-tutorials`. Mermaid is vendored. Rejected: Material for MkDocs (a
heavier dependency and a generic look) and Hugo (would need the docs moved).

**Files to modify:**
`site/`, `.github/workflows/pages.yml`, `docs-project/`, `docs/`,
`tutorials/`, `examples/jwt-proxy/`, `justfile`, `internal/docscapture/server.go`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
The site is static and takes no input. The proxy takes CLI flags and forwards
requests from loopback; it drops hop-by-hop headers, any client-sent assertion
header (matched case-insensitively) and response headers with CR or LF. It
refuses a non-loopback `--listen` and a non-http upstream.

**Security-Sensitive Operations:**
The proxy signs ES256 JWTs with a key generated per run and never stored. It
authenticates nobody and says so; it binds to 127.0.0.1 by default. The deploy
job alone holds `pages: write` and `id-token: write`.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see the acceptance criteria.

**Edge Cases:**
Pages without mermaid load no mermaid script. A filtered list view in a
screenshot needs the view-condition compiler (fixed in docscapture).

**Negative Tests:**
A request that bypasses the proxy gets 401. A rela-docs assertion that the
guest may edit fails the build when `acl.yaml` is widened.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
Generated docs drift from `docs-project/`: mitigated by `just docs` in CI.
The tutorials have no drift gate: `docs/tutorials/` is rebuilt by hand with
`just docs-tutorials`, and a stale command shows up only when someone reruns
it. Accepted for now; a CI step needs Chrome.
Effort: l.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
README.md, getting-started, concepts, schema, server-security, the API
reference, the tutorials and the new testing guide.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** the review-response entities linked to
TKT-3HP0E0X via `has-review-response`.
