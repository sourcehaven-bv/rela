---
id: PLAN-XT9IYDL
type: planning-checklist
title: 'Planning: Several-types read takes types and an id set instead of a list'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** the input of `multiTypeListPage`. Not in scope: a new endpoint,
config key or exported API, and any change in an HTTP answer.

**Acceptance Criteria:**

1. Every existing test and golden file passes unchanged.
2. An id set only removes rows, and the total matches the narrowed rows, also
when the ACL hides some of the ids: `TestMultiTypeList_NarrowedByIDs`.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small refactor)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal refactor)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal refactor)
- [x] Reviewed relevant rela concepts for prior art

**Existing Solutions:** `gatedListQuery.reach` already narrows a single-type
read to an id set, for entity dashboard cards. The several-types read reuses it.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** a struct `multiTypeRead` holds the types, the shared
request values, a function that adds the values of one type, and the optional id
set. `listPageIn` passes the id set to the gated query. The store pushdown
declines when an id set is present, as it does for a page scope.

Rejected: passing the ids as a request parameter. A caller could then set them.

**Files to modify:** `multitype_list.go`, `list_pipeline.go` and
`listpushdown.go` in `internal/httpapi`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] ~~Input validation approach defined (allowlist preferred over blocklist)~~ (N/A: no new input)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: no new errors)

**Security-Sensitive Operations:** the gated read of each type. See the threat
note in the ticket.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Edge Cases:** no id set, an empty id set, only hidden ids, an id of another
type, an unknown id, a second page, a filter.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** the merge needs one sort for all types. The sort is therefore part of
the shared request values, not of the function per type.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: internal refactor)

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: the design of the follow-up is reviewed on its own; this step changes no answer)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no separate review)
