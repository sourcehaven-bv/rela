---
id: AM-validation-selector-error-reported
type: automated-measure
title: 'Regression tests: a copy guard rule that was not decided refuses the copy'
description: Runs a guard rule whose selector fails, that reads a malformed or empty value, or that is about another type, and asserts that the rule is reported as not run and that the copy is refused.
kind: test
location: internal/validation/condition_test.go:TestSelectorEvalErrorIsReported; internal/validation/guard_test.go; internal/httpapi/copy_checks_test.go
status: active
---
