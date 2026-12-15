---
id: TKT-SZQFZVG
type: ticket
title: Correct the test coverage claim of AM-filter-list-element-types
kind: chore
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

The description of AM-filter-list-element-types claimed that every list element
type runs through the rule check and both matchers. The tests cover less. The
description now states what each test covers. Fixes #460.
