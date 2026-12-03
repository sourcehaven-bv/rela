---
id: PLAN-2CAJJE5
type: planning-checklist
title: 'Planning: List rows carry per-field _versions'
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `_versions` on list rows (property tokens; a content token only
with `include_content=true`; no relations token), the fake API, and the kanban
sending row tokens on a property column or lane move. Out: relation-backed
(`columns_from`) boards, which have their own ticket; the gantt, which already
compares the stored date with the shown date before it writes.

**Acceptance Criteria:**
1. A list row carries the same property tokens as the single GET (`TestV1ListEntities_RowVersions`).
2. A row without its body has no content token; a row with `include_content=true` has the GET's content token (same test, table cases).
3. A PATCH that echoes a stale row token gets 412 (same test).
4. A kanban column move sends the moved property's row token as a precondition (`KanbanView.test.ts`, "sends the row token of each moved property").

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small change; prior art is RES-YX09WX4 and TKT-2VDVHF)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: extends an existing in-repo contract)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: in-repo contract)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-YX09WX4 (sdui spike findings)

**Existing Solutions:** `UpdateEntityIf` (store CAS), the whole-entity ETag with
`If-Match`, and per-field `_versions`/`preconditions` from TKT-2VDVHF
(`internal/httpapi/fieldversions.go`). Only list rows lacked tokens.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `rowVersionsOf` wraps `fieldVersionsOf` on the
serialized row, clears the relations token, and clears the content token unless
the row carries its body. Tokens are hashes of wire values, so there are no
extra store reads.

Alternatives rejected (chosen by the user): a whole-row ETag with `If-Match`
gives false conflicts on a shared board; storing tokens in the database adds
write-path upkeep and still needs per-caller filtering at read time.

**Files to modify:** `internal/httpapi/{entity_read_handler,fieldversions}.go`,
`pkg/apiwire/v1/responses.go`, `frontend/src/types/entity.ts`,
`frontend/src/test/fakeApi/server.ts`, `frontend/src/views/KanbanView.vue`,
`docs/data-entry/api-reference.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** No new input. Preconditions are parsed and
validated by the existing TKT-2VDVHF path.

**Security-Sensitive Operations:** Tokens of hidden values would let a caller
test guesses. Row tokens are computed after redaction, so a redacted property
has none; the per-role golden files pin this.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See the acceptance criteria. The fake-vs-server contract
test checks that the fake API's rows match the server's.

**Edge Cases:** A row served without its body; a redacted property; a row with
no token on the client (the move is sent unguarded).

**Negative Tests:** A stale row token gets 412.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Larger list payloads, by one short token per property per row.
Accepted.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: the only doc change is the API reference, done in PR #208)

**Documentation Impact:** `docs/data-entry/api-reference.md`, per-field
preconditions section.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (Skipped: the design was an options review with the user, who picked per-field tokens on list rows; CISO review on #208 and #213 found no issues)
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** None recorded.
