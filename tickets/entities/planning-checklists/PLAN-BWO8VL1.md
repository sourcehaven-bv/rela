---
id: PLAN-BWO8VL1
type: planning-checklist
title: 'Planning: Copy guard runs named validation rules and explains a refusal'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `guard.validations` on copy definitions (load checks, kernel
check before the write, 422 `copy_guard_failed` with one error per violation,
`checks` hint on `_copies` offers, docs). The SPA change goes to rela-deck,
which now holds the SPA history, as a follow-up PR once the rela pin is bumped.
Out: `guard.when` (stays refused at load), a dry-run endpoint, running the check
in the affordance probe.

**Acceptance Criteria:**
1. A schema naming an unknown rule, or a rule that does not apply to the
source type or face, fails to load.
2. A copy whose named rule reports a violation on the source face is refused
with 422 and every violation message; nothing is written or audited as a write.
3. The same copy succeeds once the rule holds.
4. A Lua rule's per-violation messages reach the response unchanged.
5. `_copies` offers carry `checks: true` for such definitions, and building
the offers runs no rule.
6. The check reads through the caller's gate: a message cannot name an
entity the caller cannot read.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: options weighed with Jeroen in the session; he chose guard.validations)
- [x] ~~Searched for existing libraries~~ (N/A: reuses rela's validation service)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal mechanism)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `validator.GenericValidator` / `validation.Service.CheckRule` evaluate a rule
with gated reads (`appbuild.GatedReads`, `newValidator`).
- `enforce: write` refusals serialize as `v1.FieldError{Code: "rule"}`
(`internal/httpapi/write_handler.go` validationFieldErrors).
- `withAffordanceProbe` marks the `_copies` probe (`entitymanager/copylist.go`).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `metamodel.CopyGuard.Validations []string`; `validateCopies` checks each
name exists, is not repeated, applies to the `from` type, and (when the rule has
`faces:`) covers the `from` face.
- `entitymanager.Deps.CopyChecks CopyChecker` (consumer-side, one method):
`CheckCopySource(ctx, rules []string, src CopySource) ([]CopyFinding, error)`
where `CopySource{Entity, Raw}` is the source entity the copy writes from.
`writeCopy` calls it right after `planCopy`; the affordance probe never reaches
it. Findings refuse with `*CopyCheckError`. `New` rejects a nil checker when any
copy names rules; the runtime path fails closed as well.
- appbuild `copyChecker`: built in assemble from the principal-bound script
reader, gated searcher, gated traversal binder and gated relation graph. It
redacts a raw source once for the caller (`visibility.Redact`), then runs
`validation.Service.CheckRule` on that one entity per rule under one deadline.
Script and load errors become a finding "rule could not be evaluated" with
details logged; identity errors are returned as errors. Its constructor
parses/compiles every guard rule's filters and conditions and refuses a rule
whose conditions use related() when the copy reads a named face.
- httpapi: `writeCopyError` maps `*CopyCheckError` to 422
`copy_guard_failed`, `errors[]` code `rule`, empty pointer, Detail = rule name,
Message = per-violation message or the rule description. `CopyOffer.Checks`.
- Any severity refuses. The check reads what the caller can read (decision,
RR-YGUBUYV et al.).
- Alternatives rejected: `guard.lua_file` (second home for the same logic),
`when:`+`message:` (cannot express "every related risk", cannot name them).

**Files to modify:** internal/metamodel/types.go, copies.go;
internal/entitymanager/copy.go, copylist.go, manager deps; internal/appbuild
(adapter + wiring); internal/httpapi/copies_handler.go, affordances.go;
pkg/apiwire/v1; docs-project + docs (copies, schema enforce note).

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- Rule names come from schema.yaml (operator config), checked at load.
- The request supplies only the definition name and source id, as today.

**Security-Sensitive Operations:**
- Lua runs on an explicit copy request: reader runtime, no AI, 5 s timeout,
one entity. Not on any list or render path.
- Reads use the caller's gate, so messages only name readable entities and
quote only readable values. Consequence: a hidden unready entity does not block
the copy; documented for operators.
- Script error text is logged, not returned.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. metamodel load tests: unknown rule, wrong type, wrong face, duplicate.
2-4. entitymanager copy tests with a fake checker (refuse, pass, no write);
appbuild integration test with a real Lua rule over a related entity.
2. copylist test: probe never calls the checker; offer has Checks.
3. appbuild test: violation message about a hidden entity is not returned.
- httpapi handler test: 422 body shape.

**Edge Cases:**
- Rule whose `when:` does not match the source: passes.
- Script error or timeout: refuses with a generic finding.
- Nil checker with rules named: refuses (fail closed).

**Negative Tests:** load errors above; refusal leaves the target unchanged.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- A slow rule delays the copy: bounded by the 5 s Lua timeout.
- A related entity can change between the check and the write: accepted, as
for `enforce: write` relation rules; documented.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** copies section of the schema docs (guard), the
`enforce: write` Lua note, REST API docs for the 422 and `checks`.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-5GGXSR6, RR-90ZEV3D, RR-C2CDPCW, RR-CEL09C8,
RR-FKZGT11, RR-SW7CXB7, RR-YBODVXH, RR-YGUBUYV, RR-YHDFTYI (all addressed)
