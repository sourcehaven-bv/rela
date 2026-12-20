---
id: PLAN-85E0XF6
type: planning-checklist
title: 'Planning: Flows: create output relating from the subject'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `relate.from` on a flow state's `create` output, with values
`new` (default, today's direction: new entity to subject) and `subject` (subject
to new entity). Load check, run_as grant check, runtime write, docs, tests. Out:
`if_exists`/`when` on outputs (TKT-G33R2GW), faced output types (still refused),
relating to anything other than the subject.

**Acceptance Criteria:**
1. `relate: { type: mentions, from: subject }` on a person flow that creates a task loads, and a run writes `person --mentions--> task`, on every backend (appbuild test runs on the build's backend; CI runs fs, sqlite and postgres builds).
2. The default (`from` absent or `new`) keeps writing `task --about--> person`.
3. Load refuses: a relation that does not link subject to new type when `from: subject`; an unknown `from` value; a run_as without the relation grant on the subject type.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small config extension that mirrors an existing trigger option)
- [x] ~~Searched for existing libraries~~ (N/A: internal config)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal config)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** Trigger `create` outputs already take `relate.from:
subject` (`internal/flowcfg/triggers/parse.go`, `FromSubject`).
`entitymanager.LinkedCreate` already supports `RelateFrom`/`RelateFromFace`
(used by task-item conversion), with the relation ACL checked on the existing
end.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `rawRelate` gains `From string` (yaml `from`).
- `flowcfg.Output.Relate` becomes a value `flowcfg.Relate{Type, FromSubject}` (zero = no edge); the loader validates `from` ∈ {"", new, subject} and checks the relation's from/to types for the chosen direction, with direction-specific messages.
- The run_as grant check gets the subject type and asks `Relates(rel, subjectType)` for `from: subject`, `Relates(rel, newType)` otherwise.
- `flowengine.Outputs.Create` takes that `flowcfg.Relate` instead of a bare string.
- `appbuild.flowOutputs.Create` sets `RelateFrom`/`RelateFromFace` from the subject ref when `FromSubject`, else `RelateTo` as today.
- Docs: GUIDE-flows outputs section, regenerated `docs/flows.md`.

Alternative rejected: a separate `relate_from_subject:` key, because triggers
already use `relate.from: subject` and one spelling is easier to learn.

**Files to modify:** internal/flowcfg/{raw,states,check,compiled}.go,
internal/flowengine/{engine,step}.go and fakes,
internal/appbuild/flowruntime.go, tests in flowcfg and appbuild, docs-project
GUIDE-flows.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Threat model:**
- Inputs: `flows.yaml` (operator config, validated at load); the run's subject ref (engine-owned); property templates (unchanged).
- Outputs: one new relation row per create, from the subject to the new entity; the audit record; the `_produced` edge (unchanged).
- Trust boundary: the write runs as the flow's `run_as` through `entitymanager.CreateLinked`, which applies the create ACL, field gate, relation ACL on the existing end (the subject row, including row `when:` grants), cardinality and ownership rules, and audit. No new write path; only the edge direction changes.
- Abuse case: an operator config naming a relation the run_as may not create from the subject. Mitigation: the load-time grant check (early) and the runtime relation ACL (authoritative) refuse it; the output is then retried like any refused create.
- Abuse case: a direction mix-up creating an edge type the schema forbids. Mitigation: allowlist of `from` values and the from/to type check at load; entitymanager also checks the relation-type tuple at write.
- Faced subjects: flow subjects cannot be faced types (refused at load); the runtime still passes `RelateFromFace: subject.Face` rather than an address string.
- The relation ACL is decided once, before the transaction, as for any `CreateRelation`; the load-time grant check uses the widest role form, so a row-dependent grant passes at load and is judged at run time.
- A create refused at run time (row-dependent grant, a full `max_outgoing` on the subject when a state is re-entered) gives its claim back and retries with capped backoff, like every refused output today (see the worker test's `refused` flow). The docs say so.
- Out of scope: realtime.yaml outputs have their own `relate` without `from` (parity gap).

**Input Sources & Validation:** `from` is an allowlist (`new`, `subject`,
empty). Unknown values fail the load with a keyed error.

**Security-Sensitive Operations:** relation creation as run_as; authorised by
entitymanager on every write.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** flowcfg load tests (accept from: subject, refuse wrong
direction, refuse unknown from, refuse missing grant, accept a run_as whose only
right is the relation grant on the subject type); flowengine fake records the
direction; appbuild test on the build's backend writes `person --mentions-->
task` and keeps `_produced`.

**Edge Cases:** `from: new` explicit equals the default; relation declared both
ways is accepted in either direction.

**Negative Tests:** wrong direction, unknown value, missing grant (load);
refused relation ACL at runtime is covered by the existing create-failure
handling.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** stored older flow versions recompile with `from` absent, which keeps
today's direction. A flows.yaml using `from:` is a new flow version; an older
binary refuses it at load (unknown field), so a mixed-version deploy fails
closed and runs on that version wait until the new binary serves them. Effort:
s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs-project GUIDE-flows (Outputs section),
regenerated docs/flows.md.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-26N0QQP (significant), RR-S6TPIG0, RR-BO004NB,
RR-Z9UVDLU, RR-Y7WJWS1 (minor), RR-Z8DVJRW, RR-KQ045FG (nit)
