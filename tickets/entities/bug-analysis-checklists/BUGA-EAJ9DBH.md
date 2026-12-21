---
id: BUGA-EAJ9DBH
type: bug-analysis-checklist
title: 'Analysis: MCP tool results send raw backend error text over HTTP'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (TestRemoteMCP_BackendFaultHidesText failed before the fix: update_entity over a failing store answered the pq text)
- [x] Minimal reproduction steps documented (internal/dataentrywire/remote_mcp_fault_test.go)
- [x] Environment/conditions noted (remote MCP over HTTP; any backend whose error names schema, table or SQLSTATE)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined (one classifier, toolErrorResult, mirroring the BUG-E3V44J refusal set)
- [x] Regression test planned (TestNoErrorTextOutsideClientErrors, TestToolErrorResult_*, TestRemoteMCP_BackendFaultHidesText)
- [x] Related areas checked for similar issues (prompts and resources return protocol errors; bind() now classifies them; the world selector fallback wrapped its cause)
