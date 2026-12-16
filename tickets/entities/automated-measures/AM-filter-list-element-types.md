---
id: AM-filter-list-element-types
type: automated-measure
title: 'Table test: a filter clause on a list of every property type'
description: Table test of filter.Match on a list of each element type (integer, decimal, boolean, date, datetime, string, enum and a custom enum type). Typed and text elements must give the same answer. A second test calls CheckClause on lists of a subset of those types (string, integer, boolean, date and a custom enum type). A third test checks that the predicate matcher agrees with filter.Match for clauses on string lists only; other list types are not transpiled there.
kind: test
location: internal/filter/matchlist_test.go; internal/predicatefns/evaluator_test.go:TestCompileFilter_ListClauses
status: active
---
