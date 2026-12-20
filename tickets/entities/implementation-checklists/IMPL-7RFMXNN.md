---
id: IMPL-7RFMXNN
type: implementation-checklist
title: 'Implementation: MCP tool results send raw backend error text over HTTP'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code (TestToolErrorResult_HidesFaults, TestToolErrorResult_RefusalsKeepText)
- [x] Integration tests written (test full flow, not just units) (TestRemoteMCP_BackendFaultHidesText: remote MCP over HTTP with a failing store and searcher)
- [x] Happy path implemented
- [x] Edge cases from planning handled (wrapped faults, hook failures, protocol errors from prompts and resources, world selector fallback)
- [x] Error handling in place (errors surfaced, not swallowed) (every hidden cause is logged)

## Test Quality

- [x] Using fixture builders or factories for test data (projectServices, fieldGateMCPServices)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end (the remote fault test fails with the classifier forced to pass text through, and passes with it)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** With toolErrorResult forced to pass every error
through, TestRemoteMCP_BackendFaultHidesText reports the pq text for
update_entity, create_entity, delete_entity and search_entities. With the
classifier it passes. internal/mcp, mcpwire, dataentrywire, httpapi, transitions
and flowengine tests pass.

## Quality

- [x] Code follows project patterns (check similar code) (mirrors isWriteRefusal and TestNoErrorTextOutsideClientErrors from BUG-E3V44J)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds) (flowErrorResult folded into
toolErrorResult)
- [x] No security issues introduced (security review findings recorded as review responses)
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
