---
id: RR-0RWAA60
type: review-response
title: ActionError detail carries Lua binding error text
finding: run_action passes script.ActionError whole; its Detail is the Lua message, and rela.* bindings raise Go errors (including store errors) as Lua errors.
severity: significant
reason: Pre-existing and shared with the data-entry actions API, which sends the same Lua message to remote callers by design. The root cause is the rela.* Lua bindings raising store error text; fixing them is its own change across about 90 bindings.
status: deferred
---
