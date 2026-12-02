---
id: PLAN-I5C3UOZ
type: planning-checklist
title: 'Planning: Detail view as a tab of an entity page'
started: "2026-12-02"
completed: "2026-12-02"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: a `detail: true` tab on an entity page; `replaces_detail: true`
on the page, which sends the entity route to that tab. Out: `tabs:` on `views:`;
a router guard that waits for the sidebar on a cold deep link.

**Acceptance Criteria:**
1. A detail tab renders the anchor in EntityDetail (PageView.test.ts).
2. `/entity/<type>/<id>` opens the detail tab of the type's detail page, query kept, `@face` kept (EntityView.test.ts).
3. Invalid configs fail to load: no root scope, no entity_type, two detail tabs, two detail pages per type, replaces_detail without a detail tab (page_test.go).

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: medium change on an existing page model)
- [x] ~~Searched for existing libraries~~ (N/A: config and routing only)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal pattern)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** PageView already mounts EntityDetail for walk steps;
root-scoped document and dashboard tabs give the scope pattern.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** See the ticket body. Sidebar serves the tab as view
`detail` with scope `root`, and `replaces_detail` on the page header.

**Files to modify:** internal/dataentryconfig/page.go,
internal/httpapi/views_handler.go, frontend/src/views/PageView.vue,
frontend/src/views/EntityView.vue, frontend/src/types/config.ts,
GUIDE-data-entry.md.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Operator config, validated at load. The route's
entity id is used as today.

**Security-Sensitive Operations:** None new. Reads go through `/views` and the
gated anchor read; the redirect is decided from config only.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] ~~Integration test approach defined~~ (N/A: sidebar handler test covers the wire; no e2e added)

**Test Scenarios:** See acceptance criteria; TestPages_SidebarCarriesDetailTab
covers the wire.

**Edge Cases:** faced id, hidden detail tab, `?plain=1`, owned anchor
(EntityDetail keeps followOwner).

**Negative Tests:** the five config errors above.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Cold load of a deep link renders the plain screen until the sidebar
arrives, then switches. Accepted; a guard that waits could hang when the sidebar
fails.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/data-entry.md (Entity pages).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Addressed in the design: owner following kept
(EntityDetail followOwner on), query copied on redirect, faced id passed
unchanged, explicit `replaces_detail` instead of inference, walk/done_when
already refused on non-list tabs, `?plain=1` escape. Double header (page title
above the detail's own title) accepted for v1.
