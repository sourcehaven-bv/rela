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

A changeset from a script with no person behind it goes to the person ids listed in `schema.yaml` under `proposals: reviewers:`. When the list is empty, nobody gets it, and rela warns when the schema loads. Classify the new key in the Configure allowlist.
