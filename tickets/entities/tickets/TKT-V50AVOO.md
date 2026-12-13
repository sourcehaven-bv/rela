---
id: TKT-V50AVOO
type: ticket
title: has_relation and count_relations count edges from every face
kind: enhancement
priority: low
effort: s
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

`has_relation` and `count_relations` in a transition or trigger `when:` count an
entity's edges with no face filter (`OutgoingCounts`, `OutgoingCountsBatch`), so
content-scoped edges filed on one face count on every face. A draft-only edge
can satisfy a precondition on the published face. `related(...)` follows
identity edges only and is not affected.

Decide whether the counts should follow identity edges only, or the served
face's edges, and keep primed and live counts equal.

Also: the `acl.Request.GateTraversal` doc says an outgoing first hop reads the
default state's tail; the store reads identity edges with an empty tail. Check
whether that named-face refusal is still needed, and correct the doc.

## Acceptance

- A test on a faced row with a face-tailed edge pins the chosen count, primed
and live, on Performable and EnforceUpdate.
