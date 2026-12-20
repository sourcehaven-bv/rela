---
id: BUG-ME556ZQ
type: bug
title: Incoming relation meta on list reads is empty for faced identity-scoped sources
description: redactRelationMetaStrip reads the source at FromFace, which is empty for an identity-scoped edge from a faced type, so incoming edges show no meta.
priority: medium
status: backlog
severity: low
---

## Description

`affordanceService.redactRelationMetaStrip` judges an incoming edge with
`visibleRelationMetaIncoming`, which reads `sourceRow(Ref{ID, FromFace})`. For
an identity-scoped edge from a faced source `FromFace` is empty and a faced type
has no zero-face row, so the incoming edge's meta is served empty on list reads.
`conflict_gate.go` uses the same helper.

BUG-0AT37VX fixed the single-relation write routes with `relationSourceRow`,
which resolves the source as GET does. Use it here too.

Fails closed: no hidden value leaks, but visible meta is missing.
