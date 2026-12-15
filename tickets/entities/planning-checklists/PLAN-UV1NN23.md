---
id: PLAN-UV1NN23
type: planning-checklist
title: 'Planning: related() and flow runs over a conditionally read type'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** `related(...)` conditions and flow runs follow a read grant with
several branches: a `when:` on the row, named faces, or several conferring
relations. Out: a role inherited through `inherit_roles_through` stays refused
in a traversal, and stays dropped for flow runs, as today.

**Acceptance Criteria:**
1. A traversal into a type matches exactly the endpoints the user reads in a
list of that type, for conditional, conferred, face-limited and mixed grants.
2. The face read at an endpoint is the one the world ranks first among the faces
the user reads, as in a list. Both traversal properties and the gate use it.
3. A flow run is readable when its subject is readable through any direct grant,
including a conditional one. who-can names the same routes.
4. A branch that needs inheritance is refused in `related(...)` and loses only
its inherited part in the run gate.
5. memory, fs, sqlite and postgres agree. sqlite and postgres also agree at a
   read instant, which the other two do not support.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `GraphQuery.Any` and its builders (`buildAnySQL`,
`collectBranchPrimes`) already express the gate for the candidate row.
`nestedPredicateSQL` renders a hop from an endpoint alias.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `store.EndpointPredicate` gains `Any []GraphBranch`, the
read gate of the endpoint row. Branches filter the faces of the endpoint before
the world ranks them, so the rival test in `endpointFaceCond` also requires that
the rival meets a branch. Relations in a branch read today's edges and its
`Props` today's row, with the check that the id still names the same entity.
`CheckEndpointShape` refuses a branch with inheritance and an `Any` without an
entity type. `acl.foldHop` copies the branches instead of refusing them. It
still refuses a face limit that the branches do not carry. `directOnly` also
strips the inheritance from branches for the run gate.

**Alternatives rejected:** resolving the readable ids first and passing them as
endpoints, because the list is unbounded; one traversal per branch joined with
OR, because a negated traversal would then need a conjunction and every caller
would have to know.

**Files to modify:** `store/graphquery.go`, the three evaluators, `storetest`,
`acl/traversal.go`, `acl/managed.go`, the access guides.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** The branches come from the loaded policy. Values
are bound parameters.

**Security-Sensitive Operations:**
| Threat | Control |
| --- | --- |
| A traversal matches through a hidden endpoint and reveals its existence or a value | Same branches as the list; a test compares traversal and list per user |
| A negated traversal (`not related`) becomes true because an endpoint is hidden | Intended: a hidden row is nonexistent, as for a plain grant today. Such a condition was refused before and now answers; the guide says so |
| A backend ignores `Any` on an endpoint and widens the gate | Conformance suite and randomized comparison on every backend; `foldsIntoEndpoint` refuses fields it does not know |
| The gate is judged on one face and the property on another | Face filter before the rank; faced conformance cases |
| A read of the past uses an old value or a reused id | Today's row and edges; instant cases |
| Branch relation with inheritance is dropped silently and widens a negated edge | Refused in the shape check; `directOnly` leaves negated edges alone |
| A stored row with a merge conflict has no values to judge | It fails closed, as in a list |
| Statement size | One condition per role grant, and the nesting cap counts branch relations |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** `storetest` endpoint cases per branch kind, the randomized
comparison, an ACL test that compares traversal and list for every user of the
row grant fixture, and an HTTP test with a `related(...)` list filter and a flow
run.

**Edge Cases:** Unset property, two faces with different values, a world that
skips a face, negated traversal, chained hops.

**Negative Tests:** Inheritance inside a branch, `Any` without a type, malformed
`Props`.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A slower endpoint join on faced types. It adds one probe per rival
face. Effort: m.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** `GUIDE-acl-overview` and `GUIDE-acl-security`: remove
the limit.

- [x] docs/metamodel.md - New metamodel features
- [x] docs/cli-reference.md - New/changed commands
- [x] docs/data-entry.md - UI changes
- [x] AGENTS.md - New patterns or conventions
- [x] README.md - Project-level changes
- [x] N/A - Internal change, no user-facing docs needed
-->

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-39VIUKY, RR-6PKJTGD, RR-71KIDIW, RR-9N15L8N,
RR-DRQ0SW2, RR-EWF1HRZ, RR-HPFBB86, RR-JA3HL5E, RR-QH4HLOX, RR-R3G033Y,
RR-W0RBK3F
