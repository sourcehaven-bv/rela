---
id: BUG-M480G3G
type: bug
title: MCP tool results send raw backend error text over HTTP
description: MCP tools return errorResult(err.Error()) for any error, so a store fault during a remote MCP call reaches the client verbatim.
priority: high
why1: MCP tool handlers built error results with errorResult(err.Error()) for any error, including store faults.
why2: The MCP layer was written for stdio, where the caller owns the files and the process, so passing error text through was harmless.
why3: When remote MCP over HTTP was added, the read path got ACL gating but the error path kept the stdio assumption; BUG-E3V44J fixed the same leak only for the data-entry handlers.
why4: 'Nothing classified errors at the MCP boundary: errorResult took a string, so the type of the error was lost at every one of about 270 call sites.'
why5: There was no guard test that fails when a transport sends an error's text without first matching typed client errors.
prevention: toolErrorResult is the one MCP classifier; TestNoErrorTextOutsideClientErrors in internal/mcp fails when a result or refusef carries an error's text outside reviewed functions, and bind() applies the same rule to protocol errors from prompts and resources.
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Summary

MCP tools build error results with `errorResult(err.Error())` at about 270 sites
under `internal/mcp/`. Remote MCP is served over HTTP through
`dataentrywire.RemoteMCP`, so a store fault during a tool call reaches the
remote client verbatim. On postgres that text names the tenant schema, the table
and the SQLSTATE. Example: `tools_entity.go` returns the `PatchEntity` error
unchanged.

BUG-E3V44J fixed the same class of leak for the HTTP data-entry handlers; the
MCP transport was out of its scope.

## Fix direction

One MCP-side classifier. Client refusals (write refusals as classified by
`entitymanager.ClassifyCreateError` and the httpapi `isWriteRefusal` set,
argument errors, not-found, ambiguous address, forbidden) keep their text. Every
other error becomes a fixed "internal error" result and the cause goes to the
log. A guard test fails when an MCP error result carries an error text outside
the classifier.
