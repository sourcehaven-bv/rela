---
id: RR-XRHLWRQ
type: review-response
title: Collaborator-built Services leaves pileStore unset for reassembly
finding: collaboratorRefs had no pileStore, so ForReassembly of a NewFromCollaborators Services would rebuild a backend and drop injected piles.
severity: minor
resolution: collaboratorRefs carries pileStore and Services stores it.
status: addressed
---
