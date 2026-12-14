---
id: PLAN-GH2BGRQ
type: planning-checklist
title: 'Planning: Named queries in app.yaml for downstream UIs'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the `queries:` section, `query_id` reads, the exports in
`pkg/uihost/uiconf`, editing it in Configure, and the rename of the config file
and the dev user variable. Out: columns, boards and other presentation
(rela-sail), queries over several types, exports of a query, and create-and-link
in one write.

**Acceptance Criteria:** See the ticket.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the section combines existing read features)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal to rela)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal to rela)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** List `condition:`, static filters, query scopes, grouped
reads and the page tab scope already do the selection. A query reuses all of
them.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `expandNamedQuery` turns a query read into an ordinary
list read before the list handler runs. The condition and marks compile with the
other view conditions. An anchor uses the gated read of a page anchor. Rejected:
a separate query endpoint, which would need its own ACL, paging and redaction.

**Files to modify:** internal/dataentryconfig/queries.go,
internal/httpapi/namedquery.go and pagescope.go, internal/conditionlint,
internal/configedit/allowlist.go, pkg/uihost/uiconf, internal/rootfs/renamed.go
and the readers of app.yaml.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** The config is the operator's and is checked at
load. Request parameters are untrusted: only declared ones are accepted, the
rest give 400.

**Security-Sensitive Operations:** Reads only. See the threat model in the
ticket.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** Router tests under a real ACL for each request rule; config
tests for each load rule; loader tests for the old file name.

**Edge Cases:** Blank and repeated `query_id`, negative and overflowing `via`,
NUL, newline and U+2028 in values, a context that is hidden, missing or of
another type, a hidden property.

**Negative Tests:** TestNamedQuery_ThroughRouterUnderACL,
TestValidateQueriesRefuses*.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** The rename touches every project. Loading, `validate`, `migrate` and
`db load` refuse the old name and say how to rename.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/data-entry.md: new section "Queries" and a note
on the rename.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (not done: the work began as a prototype, and the threat model was written after the code)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: the review of the finished diff found them instead)

**Design Review Findings:** None before implementation.
