---
id: BUG-XGUXGH4
type: bug
title: Invalid text in a property answers 500 instead of 422
description: A write whose property text holds a NUL answers 500 'check server logs' on the HTTP API and an internal error over MCP. It should be a 422 that names the property.
priority: low
why1: The HTTP API and MCP answer every error they do not recognise as an internal error, and did not recognise this refusal.
why2: The store returned it as plain text without a type, so no caller could match it.
why3: BUG-E3V44J listed the known refusals from the entity manager and the conflict block, and missed this store rule.
why4: No test in rela sent such text through a handler. The contract test that does lives in rela-deck and runs only when the rela pin moves.
why5: Store refusals had no convention of carrying a type, so a new classifier had no list to be complete against.
prevention: The store error has a type. Tests in httpapi, mcp and proposer send it through each classifier, and TestWrite_InvalidTextIs422 drives create and PATCH.
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

## Summary

Every store refuses property text with a NUL or invalid UTF-8 (BUG-X7ICNM).
Since BUG-E3V44J, only recognised errors are a 422; all others are a generic
500. This refusal had no type, so it became a 500 on the HTTP API and an
internal error over MCP. The contract test in rela-deck found it: its fake
answers 422.

Over HTTP only the NUL reaches the store. The JSON decoder replaces an invalid
UTF-8 byte with U+FFFD before that.

## Fix

- The stores return `store.InvalidTextError`, which names the property and the
problem. `ClassifyCreateError` puts it in the class of refused values.
- An entity write that also sends relations answers 422 for invalid text in the
relation meta. The entity may have been saved by then, and the title says so.
- The unique check skips a value that no store can hold. Postgres failed on it
as a query argument, before the store could refuse it.
- A remote sync counts such a row as rejected instead of failed.
