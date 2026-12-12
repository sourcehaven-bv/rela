---
id: RR-3CTZA2Q
type: review-response
title: Rule name for a script error kept in a side map
finding: Result.scriptRules maps ScriptError pointers to rule names beside the exported slice; a hand-built Result gets Rule empty, and a copy aliases the map.
severity: minor
reason: 'Severity lowered: no caller builds a Result by hand, and an empty Rule is visible, not a wrong rule. The map is append-only and keyed by pointer, so aliasing cannot misattribute. Changing ScriptErrors'' element type touches six consumers and 44 tests for no behaviour change. TestResultErrors_ScriptErrorsOfTwoRules pins merge.'
status: wont-fix
---
