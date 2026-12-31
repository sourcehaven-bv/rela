---
id: TKT-5FF9C05
type: ticket
title: Split Services into project, access, audit, search and user-data parts
kind: refactor
priority: medium
effort: s
completed: "2026-12-24"
status: done
---

## Description

`appbuild.Services` carried two plimsoll directives (35 methods, 32 exported).
Part of TKT-N0IKN9. Its collaborators are now grouped by purpose in embedded,
unexported parts that own their fields and accessors:

- `projectIO`: the project directory, its operator files and runtime state.
- `accessPolicy`: the ACL gate, the parsed policy and the field read policy.
- `auditTrail`: the audit sink and the database audit log.
- `searchBackend`: the searcher and its gated view.
- `userData`: user state, comments, piles and CalDAV aliases.

`Services` keeps the graph, the lifecycle and the bundles built from several
parts. Its method set is unchanged and the directives are gone.
