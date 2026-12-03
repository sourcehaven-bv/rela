---
id: PLAN-ET1Q0SU
type: planning-checklist
title: 'Planning: Live subscription shape for gantt charts'
started: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: a ninth live shape, `/api/v1/_gantts/{name}`, accepting the query keys the gantt route and `getGantt` use: `root`, `q`, `filter[prop]` / `filter[prop][op]`, `world`. The hub replays it like the entity, list and view shapes and sends `live:changed`.
Out: delta frames for gantts (the answer is a tree, not a row list; `mode: delta` on this shape answers 400 `invalid_mode`, as on every non-list shape). Checking the gantt name against config at PUT time: an unknown name replays to the route's own named 404, as a GET would.

**Acceptance Criteria:**
1. `parseLivePath` accepts `/api/v1/_gantts/plan` with the four keys and rebuilds the same replay URL; it refuses a nested name, an unsafe segment, a `root` that is not an entity address, and any other key.
2. A subscriber gets `live:changed` when a visible child's date moves the folded tree.
3. A change to a child the subscriber cannot read sends no frame (the replay gates before the fold).
4. `mode: delta` on a gantt path answers 400 `invalid_mode`.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: one new parse case in an existing mechanism)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: extends the in-tree live hub)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: in-tree pattern)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
`liveView` in `internal/httpapi/livepath.go` is the model: a structural parse, an allowlist of keys and a rebuilt replay URL. `handleV1Gantt` already gates and redacts before the fold and computes `truncated` after the filter (TKT-MW28U5), so a replay as the subscriber hashes only what that subscriber may see. The gantt `q` matches in Go over redacted entities (`applyGanttUserQuery`), unlike the list `q`, which is why the list shape refuses `q` and this shape can accept it.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
Add `liveGantt` with field `gantt` (the config name). `liveShapeOf` accepts `_gantts/{name}` when `isSafePathSegment(name)`. Keys: `liveGanttKeys = keySet("root", "q", "world")`, plus `liveFilterKey`. `root` must parse as an entity address (`checkLiveID`). `String()` rebuilds `/api/v1/_gantts/{name}?...`. No change to the hub: non-list shapes already replay every round.
Alternative rejected: checking the name against `Cfg.Gantts` in the parser. The parser only gets the metamodel; threading config in for an error the replay already gives is not worth the change, and config names are not secret.

**Files to modify:**
`internal/httpapi/livepath.go`, `internal/httpapi/livepath_test.go`, a new `internal/httpapi/live_gantt_test.go`, `docs/data-entry/api-reference.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
Threat model. Inputs: the subscription path from an authenticated stream owner. The name is one safe path segment; the replay URL is rebuilt, so no other route is reachable. Keys are an allowlist; `root` is an entity address; filters match the existing regex and the route validates the property. Invalid input is a 400 at PUT naming only the client's own input.
Outputs: `live:changed` frames carry only the subscription key. The frame fires when the hash of the subscriber's own gated replay changes.
Threats: (a) existence oracle through a hidden child: blocked, the replay gates and redacts before folding and before `truncated`, so a hidden change leaves the hash unchanged (test). (b) Hidden root: the route answers the uniform 404 both before and after, so the hash does not move. (c) Cost: a gantt replay loads every row of its source types; `max_nodes` caps only the emission. So gantt subscriptions get their own caps: 2 per stream (400 `too_many_gantts`) and 4 per identity (429 `too_many_gantts`). Anonymous callers share one identity, so the 4 bound all of them together. Residual: a replay over the 10 s timeout keeps its old hash and sends nothing, and an exhausted round sends the fallback refetch; both are the existing behaviour, now bounded by the caps. (d) The `root` subtree path is chosen by data, but it runs only when every source verdict is allow-all, so no row is hidden on it.

**Security-Sensitive Operations:**
The replay as the subscriber, through the same router and ACL binding as other shapes.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
AC1: table rows in `TestParseLivePath`. AC2 and AC3: `TestLiveGantt_*` over the real router with a stream, a PUT and store writes, with an ACL that reads projects and not epics. AC4: a PUT with `mode: delta`.

**Edge Cases:**
Name with a slash or a leading dot; `root=_x`; repeated keys (passed through, as for the other shapes); unknown name (accepted; replays to 404).

**Negative Tests:**
Unknown key, `root` not an address, nested path, delta mode.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
Replay cost, covered above. Effort: s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
`docs/data-entry/api-reference.md`: add the gantt path to the list of subscribable paths.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** see review-responses linked to TKT-9D6X8OO.
