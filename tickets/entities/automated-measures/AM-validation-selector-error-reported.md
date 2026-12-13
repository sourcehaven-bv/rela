---
id: AM-validation-selector-error-reported
type: automated-measure
title: 'Regression test: a failing when: is reported and refuses a guarded copy'
description: 'Runs a rule whose when_condition: fails on a stored value and asserts that the rule is reported as not run, that other entities are still judged, and that a copy guarded by the rule is refused.'
kind: test
location: internal/validation/condition_test.go:TestSelectorEvalErrorIsReported; internal/httpapi/copy_checks_test.go:TestCopyChecks_FailingSelectorRefuses
status: active
---
