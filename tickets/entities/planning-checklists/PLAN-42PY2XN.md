---
id: PLAN-42PY2XN
type: planning-checklist
title: 'Planning: Conditional row read grants: when: on a role''s read: entry'
started: "2026-12-12"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** the rules in the ticket body. `when:` is allowed on `read:`,
`update:` and `delete:` entries, in the place of the earlier `rows:` key.

**Acceptance Criteria:**

1. A role with a conditional `read:` lists, counts, searches and GETs only the
rows where the condition holds. A GET of another row is the uniform 404.
2. A role conferred by a team edge with a `team` condition reads the team's
initiative only while `privacy == 'team'`. The owner role reads it always.
3. The verdict is the same on postgres, sqlite and fs/mem.
4. Each face row is judged on its own value.
5. A conditional `update:` or `delete:` allows the write only when its
condition and the role's read condition hold on the stored row. A readable row
answers 403, an unreadable row 404. A write to the whole entity needs the
condition on every stored face.
6. Where the read condition fails, the role adds no `visible:`, `fields:` or
`options:` grant. Where the update condition fails, it adds no `fields:` or
`options:` grant. `FieldVerdicts` and `SearchFieldScope` keep agreeing.
7. Roll-ups, gantt and list totals exclude hidden rows.
8. An unset value meets no condition.
9. The policy fails to load for: `*` as a conditional type; a type granted both
with and without a condition for one verb in one role; an undeclared, list,
datetime, roll-up or reserved property; a condition outside the compiled shape;
the flow-run type; a property that the role's own `visible:` block or a client
ceiling hides; an unknown key in an entry or a role.
10. `rela acl audit` reports a condition property that a role can write with no
`fields:` restriction.
11. Access reports credit a conditional role only on rows where its condition
holds.
12. A list page costs a fixed number of store calls at 10 and at 50 rows.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A: design discussion with three options (attribute on read
grant, relation-only, dedicated primitive) done with Jeroen; Option A chosen,
refined to row scope. Kept in `.ignored/design-row-read-by-property.md`.

**Existing Solutions:**

- `role_relations.when:` (TKT-TKSCSBT): `acl.GrantCondition`,
`CompileGrantConditions`, `appbuild/grantcond.go` compiler, bound per request.
Reused for entity conditions.
- `GraphQuery.Any` branches with `FaceIn` (per-relation face grants):
candidate-row filtering before the world ranks in pgstore (`buildAnySQL`),
sqlitestore and graphquerynaive. `Props` joins them.
- World grants split out of `Read` at load (`normalizeWorldGrants`): the
pattern for keeping existing consumers of `Read` unchanged.
- Postgres row-level security and Zanzibar-style caveats: a policy
predicate ANDed per role; same additive shape.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

1. Store (TKT-FUW942A): `GraphBranch.Props`, judged on today's row.
2. Grammar: a `read:`, `update:` or `delete:` entry is a string or a mapping
with `type` and `when`. Unknown keys fail the load. An older binary refuses the
mapping, because its verb lists are lists of strings.
3. Normalise at load: conditional entries move out of the verb lists into a
separate list on the role. Where a role reads a type conditionally, its plain
`update`, `delete`, `rename` and `convert` entries for that type move too. A
consumer that knows only the verb lists then denies.
4. Compile at wiring with the `GrantCondition` machinery of the role relations.
`NewDeclarative` refuses an uncompiled condition.
5. Read gate: a conditional global role adds a branch with `Props` and never
answers "all rows". A conferred role adds `Props` to its relation branch.
6. Write gate and field verdicts: one store query per distinct condition
answers which stored faces meet it. The entries that hold are put back on a copy
of the role, and the client ceiling clamps that copy. The existing grant
predicates then run unchanged. A page asks once for all its rows.
7. Triggers, realtime channels, audit, access reports and the docs role matrix
treat a conditional grant as a per-row grant.

**Alternatives rejected:** a separate `rows:` key (cannot limit `update:` apart
from `read:`); privacy as relations only (cannot express owner-managed sharing,
needs an all-users group); a dedicated `row_visibility:` block (would compile to
the same branches).

**Files to modify:**

- `internal/acl/policy.go`, `grantcond.go`, `readquery.go`, `resolver.go`,
`authz_write.go`, `access.go`, `abstracttypes.go`, `ceilingcompile.go`,
`declarative.go`, new `rowcond.go`
- `internal/appbuild/grantcond.go`, `appbuild.go`, `triggeracl.go`
- `internal/store/graphquery.go`, `pgstore/graphquery.go`,
`sqlitestore/graphsql.go`, `graphquerynaive/naive.go`,
`storetest/graphquery.go`, `storetest/graphdiff.go`, `storetest/worlds.go`
- `internal/affordances/resolver.go`, `searchscope.go`
- `internal/aclaudit/`, `internal/aclmap/`, `internal/docs/resolvers_acl.go`,
`internal/realtimecfg/validate.go`
- `docs-project` guides for ACL overview and security; regenerated `docs/`

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**

- `acl.yaml` `when:` (operator config): compiled against the schema at
load; anything outside the allowlisted shape fails the load. Unknown keys fail
the load.
- Entity property values (user data): only compared by store predicates;
never evaluated as code.

**Security-Sensitive Operations:**

| Threat | Control |
| --- | --- |
| Row read outside the condition | Branch props in the store query; no Go fallback on the read gate |
| List/GET/search/count disagree | One `GraphQuery`; conformance + differential on every backend |
| Field unredacted on a row the role does not apply to | Role dropped per row in FieldVerdicts; SearchFieldScope agreement test |
| Write through a role whose condition fails | Write gate checks the stored row in the store |
| Writer widens privacy | `fields:`/`options:` with `when:`; audit finding when unrestricted |
| Hidden row in aggregates | Gate before fold, unchanged; roll-up and gantt tests |
| Faced type leaks across faces | Per-face candidate filtering; test |
| Unset value judged differently | Unset matches nothing in store and propmatch |
| Ceiling bypass | Roles still resolve through `roleFor`; ceiling guard test |
| Historical view | The condition reads today's row in the read gate; a conditional role adds no grant to a historical subject |
| Condition property hidden from the role | Load check on `visible:` and on client ceilings |
| Row changes between the check and the write | The write re-checks inside its transaction |
| Link written from a row the user may not change | Judged on the source row through `update:`/`delete:`; a permission needs a readable row |
| Source row changes between the check and a link write | Accepted: judged once, documented in `acl-security.md` |
| Restore brings back a row the user may not delete | Conditions are judged on the hidden row, inside the transaction |
| A per-type check skips the conditions | `TestRawRoleCallers` pins every such caller with a reason |
| `not has_role(...)` widens | `has_role` keeps the full set of held roles |

Denials keep the uniform 404 for rows and the existing 403 shapes for
visible-but-write-denied rows; no condition text reaches a response.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**

- AC1, AC2, AC7: httpapi integration test with a privacy schema: list,
`meta.total`, GET 404, `/_search`, `?include=`, a roll-up and gantt.
- AC3, AC4: `storetest` cases for `GraphBranch.Props` (with FaceIn, under a
world, with HasInbound), `RunGraphDifferential` generator emits Props; run on
pgstore and sqlitestore.
- AC5: acl unit tests for update/delete/family ops; entitymanager test that
a PATCH through a non-matching role is refused.
- AC6: affordances tests plus new cases in
`TestSearchFieldScope_AgreesWithFieldVerdicts`.
- AC8: store case with absent, null and empty values.
- AC9: policy load table test, one row per refusal.
- AC10: aclaudit test. AC11: aclmap who-can test.

**Edge Cases:** unset/null/empty value; list value in a scalar property; two
roles, one unconditional (wins); same role global and conferred; date term with
`today()` across midnight; client ceiling denying the type; abstract type key;
faced type with differing values per face.

**Negative Tests:** the load refusals in AC9; writes through a failing role; a
principal with only a failing role gets 404, not 403.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**

- A consumer judging roles per type misses the row scope and fails open.
Mitigation: enumerate every consumer of role grants (done in planning) and add a
guard test that fails when a conditional role reaches a per-type grant check
without the row filter.
- Postgres plan cost of OR branches with JSON predicates. Mitigation: a
query budget test; derived index as a follow-up.
- Size: xl. Mitigation: land in two PRs if needed (store branch props
first, then acl).

Effort: xl.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**

- ACL overview and ACL security guides in `docs-project` (regenerate `docs/`)
- AGENTS.md: conditional roles in the read-out and search rules

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** 15 findings, linked as review responses. The plan
above covers the critical and significant ones; each is resolved in code before
this ticket closes.
