---
id: TKT-8LC2PCX
type: ticket
title: Give apiwire/v1.Config its own wire types
kind: chore
priority: medium
status: backlog
---

## Description

`pkg/apiwire/v1.Config` names `dataentryconfig` and `metamodel` types directly.
Through it, the pkg API reaches `Grid`, `RowRef`, `RowsRollup`, all metamodel
types and the `actionproposal` types, so `pkgClosureAllowlist`
(internal/archguard) must keep them. Any new field in those internal types fails
`TestPkgSignaturesNameNoCollaborators` again.

Give the wire shape its own types in `pkg/apiwire/v1`, converted at the
boundary, and remove the entries that become unreachable. Follow-up to #139,
which hid the code-facing config behind `uiconf.Config` and removed 36 entries.
