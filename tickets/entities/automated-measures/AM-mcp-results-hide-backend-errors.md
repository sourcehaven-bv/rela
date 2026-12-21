---
id: AM-mcp-results-hide-backend-errors
type: automated-measure
title: 'Test: MCP tool results carry only typed client errors'
description: Added for BUG-M480G3G. A guard test fails when an MCP result or refusal carries an error's text outside reviewed functions, and a remote MCP test injects a store and search fault and asserts the fixed internal-error text.
kind: test
location: internal/mcp/toolerror_test.go TestNoErrorTextOutsideClientErrors; internal/dataentrywire/remote_mcp_fault_test.go
status: active
---
