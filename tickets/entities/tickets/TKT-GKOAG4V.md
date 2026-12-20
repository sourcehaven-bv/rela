---
id: TKT-GKOAG4V
type: ticket
title: Erase a forgotten user from the decisions in other users' proposals
kind: enhancement
priority: medium
status: backlog
---

## Description

`rela proposals forget-user` erases every changeset that one user proposed. When
that user reviewed proposals of others, their user id stays in those changesets
as the one who decided or edited an op (`DecidedBy`, `EditedBy`). A request to
erase a person should also cover these fields, without losing which ops were
decided.

## Requirements

- `forget-user` replaces the user's id in the decision and edit fields of other users' changesets with a fixed marker, on both changeset stores.
- The audit record of `forget-user` counts these changesets too and still names no user.
- A conformance test covers a user who both proposed and reviewed.
