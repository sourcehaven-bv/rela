---
id: AM-validation-rules-compiled-at-load
type: automated-measure
title: Validation rules are compiled at schema load
description: CheckRules compiles every when/then clause and condition of every validation rule on each type it applies to; app build, rela validate and Configure refuse a schema with a broken rule.
kind: test
location: internal/validation (TestCheckRules, TestCheckRule_WhenExclusionMatchesLoadCheck); internal/appbuild (sharedbase_test); internal/projectsetup (TestValidateWithFS_BrokenValidationRule)
status: proposed
---

A broken `then:` clause used to report every entity and a broken `when:` clause
used to skip the rule, both silently. The load check turns both into a refused
schema with the rule and clause named. The load check and the runtime share one
decision for which types an untyped rule applies to, pinned by
TestCheckRule_WhenExclusionMatchesLoadCheck.
