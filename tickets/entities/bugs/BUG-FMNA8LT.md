---
id: BUG-FMNA8LT
type: bug
title: A read in the past judges a relation branch by a reused entity id
description: A read at a past moment could show a deleted entity to a user who only reads a later entity with the same id.
priority: medium
effort: s
why1: The read gate of a past read matches today's relations by entity id only.
why2: An id was taken to name one entity for good. A delete frees it for another entity.
why3: The conformance suite covered a deleted entity but not one whose id was used again.
why4: The decision on past reads (DEC-TDEF3GD) described a deleted entity as one without relations.
why5: Nothing stated that a gate on a past row must first prove that the id still names the same entity.
prevention: All gate predicates render through gateCond, which adds the check. The conformance suite runs the reused id against every gate form on both SQL backends and the reference evaluator.
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

A read at a past moment judges the read gate on today's relations (DEC-TDEF3GD).
When an entity is deleted and a new one takes its id, a relation of the new
entity also admits the old one. Branch properties already exclude a row deleted
since the moment (TKT-FUW942A); relation branches should do the same.
