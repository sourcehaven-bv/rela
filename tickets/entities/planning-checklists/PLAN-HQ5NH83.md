---
id: PLAN-HQ5NH83
type: planning-checklist
title: 'Planning: Entity page tabs: scope rows along a relation path or recursively'
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: a `scope: {along: [...], max_depth: N}` form on list and kanban tabs of an
entity page and on cards of an entity dashboard; config validation; the gated
walk at read time; the sidebar wire (`scope: "along"`); docs.

Out: gantt, document and dashboard tabs (they keep `scope: root`); named query
anchors (`via=`); content-scoped and symmetric relations on a walk; relation
ordering of rows (a walk has no single edge to order by); multi-type lists
(refused at load). The SPA change (`tab.scope === 'along'` passes `pageScope`)
is made in rela's `frontend/` in this PR and again in a rela-deck PR.

**Acceptance Criteria:**
1. A tab `scope: {along: [contains, has-task, subtask*], max_depth: 5}` on an
initiative page lists every task of every project under the initiative and their
subtasks at any depth up to 5 hops. Test: httpapi list test on a seeded graph;
storetest conformance on every backend.
2. A hidden intermediate (a project the reader cannot read) hides every task
below it, and the total does not count them. Test: ACL list test.
3. A cycle in `subtask` terminates and lists each task once. Test: storetest.
4. Config errors fail the load: unknown relation, content-scoped or symmetric
relation, a path whose last segment cannot reach the row type, a segment whose
near side the previous step cannot stand on, a repeat without `max_depth`,
`max_depth` outside 1..32 or below the number of non-repeated segments, `along`
together with `relation`/`direction`. Test: table test in dataentryconfig.
5. A walk over the row or hop cap answers 422 `read_too_large`. Test: httpapi
test with a small cap.
6. Cost: store calls are the same at 10 and 50 rows (same walk depth) and
rows read do not grow from a store of 100 to 1,000 entities when the reached
subgraph is fixed and unrelated entities grow. Test: `storetest.Counting` budget
test with `AssertScaleFree`.
7. Filters, sort, `condition:`, kanban grouping and prev/next position work
unchanged, since the walk only replaces the id set the existing page scope
produces. Test: list test with a filter and a position call.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the walk primitive and its syntax already exist in `store.AlongWalk` and `along:` roll-ups; no open design options remain)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `store.AlongWalk` (`internal/store/rollup_along.go`): a breadth-first walk of
relation segments with repeat, `MaxDepth` (≤32), per-source row cap and hop cap,
dedup of (source, id, state) triples so cycles end, and a gate per reached type.
pgstore and sqlitestore render it as ONE statement of unrolled CTE levels (a
recursive CTE cannot carry the gate subquery); memstore and fsstore use
`RollupGeneric`. `Visits: true` returns the visited entities.
- `visibility.Rollups.alongGates`/`alongQuery` build the per-type gates from
the reader's `ReadQueryFor` in the request world.
- `rollup.compileSegments` resolves `along:` segment names (canonical name
walks from→to, declared inverse walks to→from, `*` repeats) and checks the near
side of each step.
- Page scope (`internal/httpapi/pagescope.go`): `anchorReach` gives an id set
that narrows the gated list read; the pushdown declines on a page scope.
- Graph databases (Neo4j variable-length paths `-[:R*1..5]->`, Postgres
`WITH RECURSIVE`): same shape; a depth cap is standard.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

1. Config. `PageTabScope` gains `Along []string` and `MaxDepth int`
(`along`, `max_depth` keys). `along` excludes `relation` and `direction`.
2. Shared segment resolution. Move the segment resolution of
`rollup.compileSegments` into `metamodel.ResolveAlong(from, along, AlongRules)`,
returning steps (relation, direction, repeat, reached types) and problems. A
roll-up asks for `ToOneRepeat` (walks up a tree); a tab does not (walks down). A
tab also lets a canonical name whose from side the previous step cannot stand on
walk to→from when its to side can, the same inference `relation:` has. Roll-up
behaviour stays byte-identical.
3. Validation (`validateRelationScope`, the dashboard card check): the walk
resolves from the anchor type, its last step reaches the row type, `max_depth`
rules as above.
4. Read. New method `visibility.Rollups.Reach(ctx, along *rollup.Along,
source, rowType, world) (ids, overCap, err)`, reusing `alongGates` and
`alongQuery` (no second gate builder): each reached type gated by the reader's
read query in the request world (a DenyAll type is left out, so the walk does
not pass it), `Counts` = `AndCond()` on nodes of the row type only, `Visits:
true`, ONE `store.Rollup`. httpapi builds the Rollups with the request's
`readGateFromContext` gate and `worldScopeFrom(ctx)`, and answers an empty set
when the world blocks all reads. Over cap → `errReadTooLarge`. Rows are the
row-type entities reached at an END segment. Validation refuses a path whose
non-end segment reaches the row type, because the store judges `Counts` at an
entity's first arrival only.
5. `anchorReach` branches on `len(sc.Along) > 0` and calls the walk; the id
set narrows the gated list read exactly as today (rows are gated twice).
`anchorRows` returns no relation ordering for a walk. `cardReach` accepts the
walk form.
6. Wire: `SidebarPageTab.Scope = "along"`. `pageTabLinks` offers the first
step as the create link, with the step's resolved direction, only when the walk
is one non-repeated step or a first step that reaches the row type and may end
there; else none. SPA (`frontend/src/views/PageView.vue`, `types/config.ts`):
treat `along` as `relation`.

**Alternatives rejected:**
- A Go BFS over `ListRelations` per level in httpapi: N round trips per level,
gating per hop by hand, and it would duplicate the walk.
- `WITH RECURSIVE` over relations with a post-filter gate: a hidden
intermediate would still carry the walk to its descendants (leak), and the
existing design already explains why the gate cannot ride in a recursive CTE.
- A `recursive: true` flag on `relation:`: covers only one relation; the
`along:` list covers both chains and recursion with one syntax rela already
documents.

**Files to modify:**
- internal/dataentryconfig/page.go, validate.go (+ tests)
- internal/metamodel/along.go (new; moved from internal/rollup/along.go)
- internal/rollup/along.go (call the shared resolver)
- internal/visibility/walk.go (new) + test
- internal/httpapi/pagescope.go, dashboard_card.go, views_handler.go (+ tests,
budget test)
- internal/store/storetest: conformance case for a fan-out walk with a hidden
intermediate and a cycle, if not covered
- pkg/apiwire/v1/responses.go (doc of Scope values)
- docs-project data-entry pages doc; regenerate docs/

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- Config (`pages.yaml`/app config): operator-authored, validated at load
against the metamodel. Not secret.
- Request: `scope_page`, `scope_tab`, `anchor` only, as today. A request
cannot name a relation, a path or a depth; it picks a declared tab.
- The anchor goes through the gated read (`readPageAnchor`): hidden, missing
and wrong-type anchors are one 404.

**Threat model (STRIDE, judged on postgres):**
- Information disclosure, hidden intermediate: each reached entity is gated by
the reader's read query inside the store statement; the walk does not go through
an entity the reader cannot read, so its descendants are neither listed nor
counted. Pinned by an ACL list test and storetest.
- Information disclosure, row values: the ids only narrow the gated list
read; rows are row-gated and field-redacted by the existing pipeline.
- Information disclosure, existence via cap: the hop cap counts edges before
the gate, so a 422 can reveal that a hop reached more than 50,000 entities,
hidden ones included. This is the accepted ceiling of `along:` roll-ups
(docs/acl-security.md § roll-up caps); the row cap counts gated rows only.
Documented.
- Information disclosure, via `visible:`: a walk reads only edges and the
gated row selection, never a property, so field grants have nothing to leak.
- Denial of service: depth ≤ 32, per-request row cap 50,000 and hop cap
50,000, one statement under the 5 s `statement_timeout` pgstore applies to
roll-up statements; the scope is config-declared, so a caller cannot make a
deeper walk.
- Tampering/spoofing/repudiation/elevation: read-only path, identity from the
bound request; no new write.

**Security-Sensitive Operations:**
- The per-hop gate. It is built from the same `readGate.ReadQuery` every list
read uses, in the request's world. A type the reader cannot read gets no node,
so the walk stops there (fail closed). A read gate that returns neither
AllowAll, DenyAll nor a query is an error, never an ungated hop.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see acceptance criteria 1–7. Store behaviour runs on
memstore, fsstore, sqlitestore and pgstore through storetest; the httpapi tests
run on the default test app.

**Edge Cases:**
- Anchor type equals row type (`along: [subtask*]` on a task page): the anchor
is not a row.
- A row reachable by two paths appears once.
- Self-loop and 2-cycles.
- The anchor reaches nothing: empty list, total 0.
- `max_depth` exactly the number of non-repeated segments.
- An intermediate of the row type reached mid-path (counted: rows are every
visited entity of the row type).

**Negative Tests:** the config errors of criterion 4; a request naming a walk
tab with a wrong-type anchor (404); over cap (422).

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Moving the segment resolver could change roll-up validation messages:
keep messages identical; existing rollup tests pin them.
- A fan-out walk can be large: caps and a 422 instead of truncation.
- Direction inference: a canonical name walks from→to unless the step
cannot stand on the from side and can stand on the to side. For a type that
stands on both, it walks from→to; the docs say to use the inverse name to walk
the other way.
- An intermediate with no face in the request world breaks the chain (fails
closed). Documented.
- A pg statement timeout or the SQLite call limit (5 s) is a 500, as for a
roll-up there is no timeout sentinel in store. Deferred.

Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- docs-project: the entity pages section of the data-entry config docs
(`scope:` forms) and the dashboards card scope; regenerate `docs/`.
- docs/acl-security.md: a walk scope is gated per hop with the roll-up caps;
the 422 on the hop cap tells the reader that one hop from a readable entity has
more than 50,000 edges, hidden ends included.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-PXC9HRH, RR-AIDF7UV, RR-2UFVMRX, RR-NC9FZOE
(significant, planned above); RR-AKJDKQ5, RR-TDGE712, RR-HVJP24J, RR-5EEOLHR,
RR-AEBNU85, RR-JSP7S05 (minor)
