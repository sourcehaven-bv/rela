---
id: RR-RZ3BCPN
type: review-response
title: Script errors cannot be attributed to a rule by path
finding: Mapping ScriptError.Path back to a rule is ambiguous when two rules share a lua_file.
severity: significant
resolution: 'Plan: Result records the rule per script error (unexported map filled by CheckRule); Result.Errors() builds the RuleError list.'
status: addressed
---
