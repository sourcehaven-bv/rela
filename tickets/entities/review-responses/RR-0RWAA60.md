---
id: RR-0RWAA60
type: review-response
title: ActionError detail carries Lua binding error text
finding: run_action passes script.ActionError whole; its Detail is the script's error message, whose source is not classified.
severity: significant
reason: Pre-existing and shared with the HTTP actions API, which sends the same script message to callers by design. The fix spans the script bindings and both transports, so it is tracked as its own bug, BUG-NWESS91.
status: deferred
---
