---
id: RR-S0LTGB1
type: review-response
title: Lua guard rules are not checked at startup
finding: CompilesFor ignores lua/lua_file while the doc claimed startup prevents rules that cannot run.
severity: minor
reason: Loading and compiling scripts at assembly needs the script reader there; a failing script already refuses the copy as rule_unchecked and is logged. The startup doc now says only filters and conditions are checked.
status: wont-fix
---
