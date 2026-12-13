---
id: IMPL-7765BOS
type: implementation-checklist
title: 'Implementation: Proposal write mode in policy'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] Using fixture builders or factories for test data
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** On a scratch project with the built CLI: `rela mcp
--propose` refused `create_entity` and answered `list_entities`; a scheduled
script with `writes: propose` failed at its create and no ticket appeared; both
left one `denied-write` row; `rela acl map --as agent` printed the mode; `rela
acl audit` listed A17 and A18; a policy with `write: propose` did not load.

| Criterion | Test |
| --- | --- |
| 1 | `TestWriteMode_EveryRouteRefuses`, `TestWriteMode_ToolsRefuse`, `TestWriteMode_GuardedBindingsRefuse`, `TestWriteMode_WebhookRefuses` |
| 2 | `TestWriteMode_ClientBaseline`, `TestWriteMode_PolicyErrors` |
| 3 | `TestRunTaskJob_WriteMode`, `TestForEach_ChildWriteMode` |
| 4 | `TestWriteMode_ToolsRefuse`, `TestMcpCmd_WriteMode` |
| 5 | `TestWriteMode_EveryManagerWriteRefuses`, `TestWriteMode_GuardedCopyRefuses` |
| 6 | `TestACLAudit_ProposingTasks`, `TestACLMap_ShowsProposalMode` |
| 7 | the existing suites |

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
