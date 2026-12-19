---
id: TKT-GRYBHQK
type: ticket
title: Push submitted changesets to a reviewer pile
kind: enhancement
priority: high
effort: s
status: backlog
---

## Description

Split from TKT-45J3MAF. When a changeset is submitted, push it to the review
pile of its reviewers. A pile item gains a changeset kind, because a changeset
of creates only has no entity ref. The push runs as a job. Design: section 5 of
the plan of TKT-45J3MAF.

## Decision (Jeroen, 2026-12-16)

The push is configured in `flows.yaml`, through the existing notification system, not with a fixed list of person ids. A new trigger event fires when a changeset is submitted (`on: { changeset: submitted }`, optionally limited with `entity:` to changesets that touch a type). Its outputs are `notify` outputs with the existing recipient specs (`property`, `via`, `end`), worked out from the entities the changeset touches. It applies to every submitted changeset, from a script or a person. Each recipient sees only the ops they may review. This replaces the earlier `proposals: reviewers:` list.
