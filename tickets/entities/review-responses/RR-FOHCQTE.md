---
id: RR-FOHCQTE
type: review-response
title: 'relations: counts every face of the source'
finding: checkRelationConstraint lists edges by EntityID only, so a draft guard could be satisfied by the published face edges.
severity: significant
resolution: 'CompilesFor refuses relations: constraints on a named face, like related(...). The guide shows Lua filtering r.from_face == entity.face, and the HTTP fixture uses that filter. Face-blind counting in ordinary validation is pre-existing and reported as a follow-up.'
status: addressed
---
