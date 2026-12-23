---
id: AM-invalid-text-is-a-refusal
type: automated-measure
title: 'Test: property text no store can hold answers 422'
description: Sends a NUL through create, PATCH and relation meta requests and expects a 422 with the reason. The same error goes directly through the flow, MCP and proposal classifiers.
kind: test
location: internal/httpapi/write_fault_test.go TestWrite_InvalidTextIs422, TestWrite_InvalidRelationTextIs422, TestWriteFlowError_InvalidTextIs422; internal/mcp/toolerror_test.go; internal/proposer/refusals_complete_test.go
status: active
---
