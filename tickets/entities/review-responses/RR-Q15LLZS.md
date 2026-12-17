---
id: RR-Q15LLZS
type: review-response
title: Relation bodies answer hard errors before the relation 403
finding: In a body with relations, a validation, face or conflict error now answers before the relation gate.
severity: minor
reason: CreateEntity gives the same answer for the same body; no existence is disclosed and bodies without relations are unchanged.
status: wont-fix
---
