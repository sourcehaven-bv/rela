---
id: RR-PW5O75N
type: review-response
title: Malformed typed value now counts as empty
finding: '[security] prop= on a typed field compiles to entity.p == nil; an unparseable stored value binds as nil, so it counts as empty where filter.MatchAll counted it present. Unpinned by tests.'
severity: minor
resolution: Kept the engine's rule (off-type reads as nil, as in every condition); pinned by TestTypedEmptyValueForms_MalformedValueIsEmpty and documented in GUIDE-schema; analyze properties reports such values.
status: addressed
---
