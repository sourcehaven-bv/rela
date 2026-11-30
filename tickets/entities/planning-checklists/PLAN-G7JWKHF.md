---
id: PLAN-G7JWKHF
type: planning-checklist
title: 'Planning: Add a Hooks docs page that maps events to rela features'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: one new guide `docs-project/entities/guides/GUIDE-hooks.md`,
generated `docs/hooks.md`, a nav entry under Automate in `site/mkdocs.yml`. Out:
any code change; a before-save Lua hook (researched in a separate session, not
documented as existing).

**Acceptance Criteria:**
1. The page opens with a table that maps each event to its rela feature. Test: read the page.
2. Eight recipes, each run in a scratch project. Test: run every recipe with `rela` and `rela-server`.
3. `mkdocs build --strict` passes and every anchor resolves. Test: `just site` plus an anchor check on the built HTML.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: docs-only page over existing features)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: documentation only)
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** The structure follows a common hooks-docs layout
(event table, then recipes). Content comes from `docs/flows.md` § Triggers,
`docs/schema.md` § Computed properties and `enforce: write`,
`docs/data-entry.md` § Actions, `docs/scheduled-tasks.md`, `docs/mail.md` and
`docs/webhooks.md`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] ~~Dependencies identified (packages, APIs, types)~~ (N/A: no code)

**Technical Approach:** A new guide entity rendered by `just docs`; each recipe
links to the reference section instead of repeating it. Alternative: a section
in `flows.md`; rejected because half the events are not triggers.

**Files to modify:** `docs-project/entities/guides/GUIDE-hooks.md`,
`docs-project/relations/GUIDE-hooks--*`, `docs/hooks.md`, `README.md`
(generated), `site/mkdocs.yml`.

## Security Considerations

- [x] ~~Input sources identified (user input, config, external APIs)~~ (N/A: documentation only)
- [x] ~~Input validation approach defined (allowlist preferred over blocklist)~~ (N/A: documentation only)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: documentation only)

**Input Sources & Validation:** N/A.

**Security-Sensitive Operations:** The recipes use the `http` and `mail`
capabilities. The page shows the mail `recipients:` allowlist, notes that a
button runs as the clicking user, and points to the scheduler's identity rules.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** Each recipe runs in `/tmp` scratch project: mail through a
script transport to a local listener, HTTP push to a local listener, scheduler
first run, action through `POST /api/v1/_action`.

**Edge Cases:** Re-entering in-progress creates no second checklist; removing
the last blocked-by clears the flag.

**Negative Tests:** Done without resolution is refused; the Reopen action on an
open ticket is refused with `action_not_available`.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] ~~Security risks assessed (see Security Considerations)~~ (N/A: documentation only)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Recipes drift from the code. Mitigation: each links to its reference
section.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** New `docs/hooks.md`; README index row (generated).

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: docs-only change with no design)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)

**Design Review Findings:** None.
