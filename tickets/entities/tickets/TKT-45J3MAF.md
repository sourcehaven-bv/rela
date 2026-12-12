---
id: TKT-45J3MAF
type: ticket
title: HTTP API for changesets
kind: enhancement
priority: high
effort: m
status: backlog
---

## Description

Endpoints to list, show, edit an op, accept a selection and reject changesets.

- The proposer reads its own changesets. A reviewer sees an op only when they may read its target entity, or create its type for a create; other ops stay pending and are shown as a count.
- Accept checks the reviewer's ACL per op and applies through the entitymanager apply step.
- Submission pushes the changeset to a reviewer pile.
