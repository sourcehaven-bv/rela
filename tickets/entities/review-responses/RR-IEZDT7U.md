---
id: RR-IEZDT7U
type: review-response
title: Traversal ids deduplicated by id only
finding: '[security] seenID in ruleTraversals is keyed by id; an id under two types could be left unasked for the second (fails closed).'
severity: minor
resolution: Keyed by type and id.
status: addressed
---
