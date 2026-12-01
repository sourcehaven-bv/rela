---
id: RR-2DC33YC
type: review-response
title: Conditional lift on a faced source checks the row face only
finding: For an identity-scoped edge the write gate asks for the verb on every declared face; the conditional lift asked about the row's face only, so a draft-only role could lift create while another role satisfied the gate.
severity: significant
resolution: relationVerbHolder takes the relation type and asks every declared face unless the edge is content-scoped in a conditional verdict. TestRelationUnion_FacesFollowTheWriteGate pins both scopes.
status: addressed
---
