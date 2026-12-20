---
id: RR-P5CQF22
type: review-response
title: Only ApiErrorRun messages are hidden
finding: An ApiErrorPanic keeps the panic value and stack; a panicking binding could print a value.
severity: significant
resolution: scriptError now hides every error type except ApiErrorSyntax.
status: addressed
---
