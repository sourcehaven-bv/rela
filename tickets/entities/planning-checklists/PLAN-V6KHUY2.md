---
id: PLAN-V6KHUY2
type: planning-checklist
title: 'Planning: Make the rendered body diff item-level and link-safe'
started: "2026-12-01"
status: done
completed: "2026-12-01"
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: `renderedDiff.ts` unit split (list items, table rows), similarity pairing,
word diff on rendered HTML, formatting and move markers, styles in
`RlRenderedDiff.vue`. Out: side-by-side layout, sentence-level diff of rewritten
paragraphs, folding unchanged items inside a changed list.

**Acceptance Criteria:**

1. A one-word edit in a list whose items hold links or code marks one item.
2. An item inserted into a numbered list marks one added item, despite renumbering.
3. An inserted paragraph does not hide the edit of the paragraph after it.
4. A ticked task box shows as the box changing.
5. Bold-only and link-target changes are visible.
6. Output stays free of injected markup.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small change; a demo page compared four renderings of 11 cases instead)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**

- htmldiff-style token diffs (tags atomic) inspired the HTML word diff; no new
  dependency, `marked` was already used.
- Reused `lcsOps`, the safe renderer and `collapseUnchanged` from TKT-3WJDLGB.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

Split both sides into units, LCS on unit keys, align changed runs by word
similarity (Jaccard >= 0.3), word-diff paired units on rendered HTML keeping the
after side's tags, regroup list items and table rows into nested lists/tables.
Alternative "item-level with markdown markers" was rejected: it still falls back
on links and code.

**Files to modify:**

`frontend/packages/rela-components/src/components/doc/renderedDiff.ts`, its
test, `RlRenderedDiff.vue`, `RlRenderedDiff.stories.ts`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**

Entity bodies (user-authored markdown). Raw HTML is escaped and URLs allowlisted
by the existing renderer; the diff only reorders tags that renderer produced.

**Security-Sensitive Operations:**

`v-html` in `RlRenderedDiff.vue`; covered by escape tests.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] ~~Integration test approach defined (not just unit tests)~~ (N/A: pure function plus CSS; checked in Storybook)

**Test Scenarios:**

One unit test per criterion in `renderedDiff.test.ts` (`diffBlocks structure`).

**Edge Cases:**

Empty sides, nested lists, heading level change, punctuation and entities,
very large paragraphs and whitespace runs (time caps).

**Negative Tests:**

Raw HTML and `<ins>` typed as text stay escaped; unsafe link schemes dropped.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**

Quadratic alignment on huge runs: capped, falls back to positional pairing.
Effort: s.

## Documentation Planning

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: no guide describes the diff rendering)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: no docs change)

**Documentation Impact:** N/A

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: approach was reviewed with the user through the demo page before implementation)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)

**Design Review Findings:** none
