---
id: PLAN-4QKOSNH
type: planning-checklist
title: 'Planning: Answer a refused CalDAV move so the client does not drop the to-do'
started: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: the answer of a CalDAV `PUT` that puts an existing to-do into a collection
it is not in yet (a join, `joining` in `updateFromTodo`), when the membership
edge is refused by the ACL (`*acl.ForbiddenError`) or by a cardinality bound
(`*entitymanager.CardinalityError`). Since TKT-ZNS7V8 a join refused by a
`relations:` rule already answers `403`.

Out: edits of a to-do in a collection it is already in (they keep the
accept-and-serve answer), creates (a denied create answers `404`), `DELETE`
(answers `403` already), and the field part of a `PUT` (a denied field write
keeps the accept-and-serve answer).

**Acceptance Criteria:**
1. A join that the ACL refuses answers `403` and leaves the to-do in its old
   collection. Test: role without a create grant on the membership relation,
   `PUT` the to-do into a second collection.
2. A join that a cardinality bound refuses answers `403`. Test: a
   `max_outgoing: 1` membership with an edge to a collection the caller cannot
   read, so the join cannot replace it.
3. A refused edit of a to-do already in the collection still answers success
   with the stored to-do and no ETag. Test: existing "edit a member" case.
4. A refused join answers the same way for every cause: `relations:` rule, ACL
   and bound.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A (small change)

**Existing Solutions:**

- `updateFromTodo` in `internal/httpapi/caldav_write.go` already answers `403`
  for a join a `relations:` rule refuses (TKT-ZNS7V8). `caldavWriteError` maps
  all three refusals to `403`.
- `docs/caldav-clients.md` records the client behaviour: Thunderbird moves by
  `PUT` into the target and then `DELETE` from the source. Apple Reminders
  deletes first and creates a new UID, which is a create, not a join.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

Revised after the design review. A `PUT` joins when the collection is dynamic
and the membership edge is not stored, judged at the face the caller reads
(`joinsCollection`). Only for an ambiguous to-do in a face-scoped membership
does the alias decide, because no readable face can be named. A `PUT` that is
not a join writes no membership. Every refusal of a join (ambiguous address,
refused field patch, ACL, `relations:` rule, bound) answers `refusedJoin`: one
`403` with a fixed body. An edit of a member keeps the accept-and-serve answer.
A field patch written before a refused join stays.

**Alternatives considered:**

- Keep success for ACL and bound refusals: rejected, because Thunderbird then
  sends the `DELETE` from the source and the to-do ends up in no collection.
- Roll back the field patch on a refused join: rejected as out of scope; the
  patch is a separate allowed write, and the guide already documents it.

**Files to modify:**

- `internal/httpapi/caldav_write.go`
- `internal/httpapi/caldav_relation_rules_test.go` (or a sibling test file)
- `docs-project` guides GUIDE-caldav-clients and GUIDE-caldav, then `just docs`

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**

The CalDAV request (path, UID, body) from an authenticated client. No new
input is read; only the status of an existing refusal changes.

**Security-Sensitive Operations:**

- Threat: the status as an existence oracle. A join is only reached after the
  to-do resolved as readable and its field patch was authorized, and the target
  collection is one the client can list. The refusal names the relation type
  and rule, not a hidden row.
- A bound refusal can come from a membership edge the caller cannot read.
  `403` says the join failed; the old success answer said the same through a
  later listing of the target collection, which does not include the to-do.
  So the `403` reveals nothing new. The error text must not name the hidden
  edge: check the `CardinalityError` message.
- Denied writes stay audited by the manager, unchanged.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**

Through the CalDAV router, as the existing `TestCalDAV_RelationRules`:
criteria 1 and 2 as new cases, 3 as the existing "edit a member" case, 4 by
checking the three cases give the same status and leave the old membership.

**Edge Cases:**

- A single-valued membership whose old edge is visible: the join replaces it
  (`ReplaceRelations`); a refused remove of the old edge answers `403`.
- A join into a static collection (no membership relation): unchanged.

**Negative Tests:**

- After each refused join the old membership is still stored and no new one is.
- The `403` body does not contain the id of an unreadable entity.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**

- Thunderbird keeps a stale local copy after a `403` (documented). Accepted:
  the to-do stays in its old collection instead of being lost.
- Operators relying on the silent success for ACL-refused joins see `403`s.
  Mitigation: upgrade note in the CalDAV clients guide.

Effort: s.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**

GUIDE-caldav-clients ("What a client does when a write is refused") and the
ACL guide's CalDAV paragraph.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-66UB7C7, RR-1SXTV9E (significant, addressed); RR-RZKUQWE, RR-19KGHZS, RR-3PQ5QXW (minor, addressed).
