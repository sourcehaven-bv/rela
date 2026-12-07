---
id: PLAN-SCJUCT9
type: planning-checklist
title: 'Planning: Push date comparisons against today() and now() down to the store'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In scope:
- Lower `==`, `~=`, `<`, `<=`, `>`, `>=` between a scalar `date` property in the default `YYYY-MM-DD` format and (a) a date or datetime literal, (b) `today()`, (c) `now()`. Both operand orders. Inside `and`/`or`/`not`.
- A new store order kind `store.OrderDate`: the stored value must be a `YYYY-MM-DD` string (graphquerynaive also accepts a time.Time at UTC midnight, an unquoted YAML date); it then compares byte-wise. Any other value matches no ordered operator. Implemented in graphquerynaive, pgstore (C collation, same expression the derived index uses) and sqlitestore.
- `today()` and `now()` are bound from the operation's read time on ctx (`internal/readtime`), never SQL `now()`. Without a read time they decline.
- Canonical storage on the entity write path: a parseable value of a default-format `date` property is stored as `YYYY-MM-DD` text (next to `storeDecimalsAsText`).
- A data migration step `canonicalize_dates` (optional `entity:`) that rewrites stored values the same way and notes values it cannot read.

Out of scope:
- `datetime` properties, `date` properties with a custom `format:`, list dates, rollups (still decline, with a reason).
- `current_user` inside `related()` (separate follow-up).
- Removing the desktop notification Go scan (TKT-1X1X24O).
- Relation property writes (not read by list conditions).

**Acceptance Criteria:**
1. `entity.due <= '2026-12-04'`, `entity.due == '2026-12-04'`, `entity.due ~= '2026-12-04'`, `entity.due > today()` lower in `queryplan.LowerConditionExplained` with a read time, and MCP `list_entities` answers them.
2. Store answers match the Go evaluator (LoweringSemantics) on every backend, including unset, `TBD`, list, number and time.Time values (storetest conformance + graphdiff differential).
3. `today()`/`now()` without a read time decline with a reason; datetime and custom-format dates decline with a reason.
4. Writing `due: 2026-12-04T10:00:00Z` to a `date` property stores `2026-12-04`; `TBD` is left as is.
5. `canonicalize_dates` rewrites legacy values and reports unreadable ones without changing them; running it twice changes nothing.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the design follows the existing TKT-8HY05WB order kinds and TKT-TKSCSBT PropIsDate; no open approach question)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: store contract is rela-specific)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `store.OrderString` / `store.OrderInteger` (internal/store/graphquery.go) and their three backend renderings: the pattern for a typed order kind.
- `store.PropIsDate` (TKT-TKSCSBT): the date shape guard already in all backends; OrderDate reuses its shape check.
- `queryplan.lowerCompare` integer arm: `==` as `>= and <=`, `~=` as its negation.
- `entitymanager.storeDecimalsAsText`: precedent for canonical text storage on write.
- `datamigration.convertStep`: precedent for coercing stored values with notes.
- `predicatefns.Bind`: today() is UTC midnight of the read time, now() the read time in UTC.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
1. predicate: `Comparison` gains `Date bool` and `Func string`. `treeComparison` reads `RecordVar.attr <op> <Date literal | today() | now()>` for a DateType attribute. A literal's Value is the instant in RFC 3339 (UTC, nanoseconds). `Func` names the zero-arg call; listed functions come from a new `PrefilterSpec.DateFuncs`.
2. queryplan: `lowerer` gets a `readTime`. A date leaf lowers only for a scalar, non-rollup `date` with the default format on every type. The operand instant T: literal, today() = UTC midnight of read time, now() = read time. Stored values are UTC midnights d, so with D = UTC floor of T and `exact` = T is midnight: `<` → exact ? `< D` : `<= D`; `<=` → `<= D`; `>` → `> D`; `>=` → exact ? `>= D` : `> D`; `==` → exact ? `>= D and <= D` : false; `~=` → not(==). All leaves use OrderDate.
3. New `LowerConditionRollupsAt` / read-time-aware entry used by appbuild with `readtime.From(ctx)`. Other callers keep the zero read time (today()/now() decline).
4. store: `OrderDate` kind; validate Value is a `YYYY-MM-DD` shape. naive: `isDateShape` then compare text (time.Time formatted). pg: `jsonb_typeof = 'string' AND txt COLLATE "C" ~ shape AND txt COLLATE "C" op $v`. sqlite: `type = 'text' AND raw GLOB shape AND raw op ?`. visibility `absentLeaf` admits OrderDate.
5. metamodel `CanonicalDate(pd, v) (any, bool)`; entitymanager calls it in `normalizeStoredProps`; datamigration step `canonicalize_dates` uses it.
6. storetest: OrderDate conformance cases; graphdiff adds OrderDate targets.

Alternatives rejected:
- `PropIsDate AND OrderString`: fails on fs, where an unquoted date is a time.Time and OrderString needs a string.
- Rejecting non-canonical values in Go under LoweringSemantics: would change existing view results for legacy rows.
- SQL `CURRENT_DATE`: transaction time, not the request read time; differs from Go.

**Files to modify:** internal/predicate/{condtree.go,prefilter.go},
internal/predicatefns/currentuser.go,
internal/queryplan/{conditionlower.go,rollupleaf.go},
internal/appbuild/conditionlower.go, internal/store/graphquery.go,
internal/store/graphquerynaive/naive.go, internal/store/pgstore/graphquery.go,
internal/store/sqlitestore/graphsql.go,
internal/store/storetest/{graphcond.go,graphdiff.go},
internal/visibility/fieldcond.go, internal/metamodel/validation.go
(CanonicalDate), internal/entitymanager/{decimals.go,rowops.go},
internal/datamigration/steps.go, docs-project pages for conditions and
migrations, tests alongside.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- Condition text from MCP/HTTP callers: parsed by the predicate compiler; literals are typed at compile time; the store gets a validated `YYYY-MM-DD` Value as a bound parameter (no SQL text from input). `ValidatePropPredicates` refuses a malformed OrderDate Value on every backend.
- Stored values: any shape; a value OrderDate cannot read matches no ordered operator, as Go reads it as nil.
- Read time: server-side clock on ctx, not caller input.

**Security-Sensitive Operations:**
- Threat model: (T1) ACL bypass via pushdown — lowering only replaces Go evaluation; the read gate and the visible-field rule (caller pushes only when every read attribute is visible) are unchanged, and `absentLeaf` keeps the hidden-field rewrite exact. (T2) Existence oracle via mismatched answers — differential tests pin store == Go. (T3) SQL injection — values are parameters. (T4) Data loss in migration — unreadable values left unchanged with a note; idempotent. (T5) DoS — leaf counts still capped by MaxCondLeaves; == emits 2 leaves.
- Errors name the construct and the reason, never a stored value.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. AC1: queryplan table tests for each operator, both operand orders, literal/today()/now(), and in or/not; an MCP list_entities test with a date condition.
2. AC2: storetest OrderDate cases (all backends via conformance) and graphdiff random differential with date values; queryplan test that compares lowering against Go LoweringSemantics on a fixture of values.
3. AC3: decline tests with reasons for datetime, custom format, list date, today() without read time.
4. AC4: entitymanager test for canonical write.
5. AC5: datamigration step tests (rewrite, note, idempotent).

**Edge Cases:** unset, empty string, `TBD`, `2026-02-30` (shape matches;
documented as PropIsDate does), number, list, time.Time midnight and
non-midnight, RFC 3339 with offset, now() exactly at midnight, literal with time
part.

**Negative Tests:** OrderDate with Value `2026-1-1` or on a non-ordered operator
→ ErrInvalidQuery; datetime property → declines.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Legacy non-canonical values answer differently in store and Go until migrated. Mitigation: canonical writes, the migration step, docs telling operators to run it.
- Calendar-invalid `2026-02-30` passes the shape check (Go reads it as nil). Mitigation: same accepted residual as PropIsDate; write validation refuses it.
- Effort: l.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs-project page on list/query conditions (date
comparisons now answered by the store), data migrations page
(`canonicalize_dates`).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** go-architect review; RR-6STM1C2, RR-AH335KR,
RR-CBKWXF8, RR-RSORXA3 and two minor ones. Plan changes: Date added to
lowerableOrdered (nil date ordered = false under LoweringSemantics);
CanonicalDate truncates in UTC; OrderDate checks calendar validity on every
backend; == / ~= against a non-midnight instant declines; read time passed as
queryplan.Request{Identity, ReadTime}; cached lowerings pass zero ReadTime.
