---
id: RR-MPS4EJT
type: review-response
title: Rendering a command document writes the document cache
finding: The first render of a command document stores its output in the state store.
severity: nit
reason: The cache holds output derived from the entity and the operator's command. The caller chooses none of it.
status: wont-fix
---
