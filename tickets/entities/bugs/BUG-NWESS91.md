---
id: BUG-NWESS91
type: bug
title: Action script error messages are not classified before they reach clients
description: run_action (MCP and HTTP) sends a script error's message to the caller without classifying where the text came from. Follow-up of BUG-M480G3G.
priority: high
effort: m
status: backlog
---

## Summary

Follow-up of BUG-M480G3G (review response RR-0RWAA60). A failed action script
returns its Lua message to the caller on MCP and on the HTTP actions API. That
message is not classified the way tool errors now are. Decide which messages are
written for the caller and hide the rest, with the cause in the log.
