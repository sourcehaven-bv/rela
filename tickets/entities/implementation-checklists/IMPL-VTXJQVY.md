---
id: IMPL-VTXJQVY
type: implementation-checklist
title: 'Implementation: IdP webhook principal is outside the reserved prefix'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Development

- [x] Use system:webhook:idp: for IdP events. Move legacy ACL grants on validation, warn, reject conflicting assignments and preserve historical audit classification.

## Quality

- [x] Principal, ACL and visibility packages passed. The HTTP tests verify reserved principal rejection and the Lua action identity.
