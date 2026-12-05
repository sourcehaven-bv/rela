---
id: IMPL-746C76S
type: implementation-checklist
title: 'Implementation: Global face-scoped read grant hides faces a conferred role grants'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code (TestReadQuery_GlobalFaceGrantKeepsConferredFaces)
- [x] Integration tests written (TestReadGate_AgreesWithReferenceModel: PermitsReadFace, ReadQuery through the store, FieldVerdicts and SearchFieldScope against a reference model)
- [x] Happy path implemented
- [x] Edge cases from planning handled (conferred faces inside the global set keep the AllowAll shortcut; empty member set keeps it; conditional edges keep their when on their branch)
- [x] ~~Error handling in place~~ (N/A: pure query composition, no error paths added)

## Test Quality

- [x] Using fixture builders or factories for test data (random scenario builder; mustCreate helpers)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: no UI or CLI surface changes; the randomized test drives the single-row and list paths end to end on memstore, and RunGraphDifferential covers the query shape on sqlite)
- [x] Each acceptance criterion verified with test scenario from planning (owned draft readable, unowned draft refused, list path agrees)
- [x] ~~Edge cases manually verified~~ (N/A: covered by 1,500 randomized scenarios; both tests fail on the old code)

**Verification Evidence:** Both new tests fail on the old readquery.go (92
disagreements in the randomized test) and pass with the fix. go test passes for
acl, affordances, visibility, httpapi, mcp, search and entitymanager; sqlite
graph differential passes; golangci-lint, arch-lint, comment lint and plimsoll
are clean.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities (branch loop extracted into conferredBranches) — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced (security review requested)
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
