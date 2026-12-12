---
id: RR-36I1X8L
type: review-response
title: Untyped-rule exclusion semantics underspecified
finding: 'Unclear how several when: clauses, then:, and conditions interact when an untyped rule names a property only some types have.'
severity: significant
resolution: 'Plan: a type is excluded when any when: clause names a property it lacks; then:/when_condition/then_condition are checked on the remaining types; none remaining is an error.'
status: addressed
---
